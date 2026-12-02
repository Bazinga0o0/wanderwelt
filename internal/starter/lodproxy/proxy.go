// Package lodproxy ist der lokale Weiterleiter des Starters für die
// lodsync-Mod (Client-Mod für ferne LODs).
//
// Der Koordinator kennt kein Token der Mod, sondern nur die Anmeldung des
// Spielers über tunneld. Der Starter stellt deshalb auf 127.0.0.1 einen
// Dienst bereit, der AUSSCHLIESSLICH die LOD-Abfragen der Mod
//
//	GET|HEAD /v1/lod/stand
//	GET|HEAD /v1/lod/region/{x}/{z}[?since=<unix-sekunden>]
//
// mit der Anmeldung des Starters (wie dessen eigene Koordinator-Aufrufe) an
// den Koordinator der richtigen Gruppe weiterreicht. Alles andere ist 404;
// nie wird ein weiterer Endpunkt des Koordinators durchgereicht.
//
// Weil damit auf dem PC des Spielers ein Dienst mit seiner Identität läuft,
// ist er streng abgesichert (jede Prüfung hat einen Test, und jede Prüfung ist
// durch eine Mutationsprobe belegt):
//   - nur 127.0.0.1, zufälliger Port;
//   - Pflicht-Header X-Wanderwelt-Token mit einem je Start erzeugten
//     Geheimnis (256 Bit), konstantzeitiger Vergleich, sonst 401;
//   - Host-Header nur 127.0.0.1:<port> oder localhost:<port> (DNS-Rebinding),
//     sonst 403;
//   - keine CORS-Header; ein Origin- oder Sec-Fetch-Site-Header (Browser) wird
//     mit 403 abgewiesen;
//   - nur GET und HEAD, Pfad-Whitelist, Größenlimits für Anfragezeile und
//     Header, nichts vom Client (Cookie, Authorization, Identitäts-Header)
//     geht weiter, von der Antwort nur eine Whitelist an Headern;
//   - Zeitgrenzen, höchstens 4 gleichzeitige Anfragen, Abbruch zum
//     Koordinator, wenn der Client geht; die Antwort wird gestreamt;
//   - Geheimnis und Identität des Spielers stehen in keinem Log.
//
// Port und Geheimnis stehen in lodsync-starter.json (datei.go).
package lodproxy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// HeaderToken trägt das Geheimnis, HeaderServer die Minecraft-Adresse des
	// Servers, mit dem der Spieler verbunden ist.
	HeaderToken  = "X-Wanderwelt-Token"
	HeaderServer = "X-Wanderwelt-Server"

	// MaxGleichzeitig: so viele Weiterleitungen laufen höchstens gleichzeitig;
	// weitere bekommen sofort 429 mit Retry-After.
	MaxGleichzeitig = 4

	tokenBytes = 32 // 256 Bit

	// Größenlimits: MaxHeaderBytes gilt für Anfragezeile und Header zusammen
	// (Go rechnet 4096 dazu), maxURI für die Anfragezeile allein.
	maxHeaderBytes = 4096
	maxURI         = 256
	maxHeaderZahl  = 40

	readHeaderTimeout = 5 * time.Second
	idleTimeout       = 30 * time.Second
	// kopfTimeout: so lange darf der Koordinator mit dem Antwortkopf warten
	// (die Mod wartet selbst höchstens 60 s darauf).
	kopfTimeout = 50 * time.Second
	// leerlaufTimeout: so lange darf im Strom (vom Koordinator wie zum
	// Client) nichts fließen.
	leerlaufTimeout = 30 * time.Second
	// gesamtTimeout begrenzt eine Weiterleitung insgesamt.
	gesamtTimeout = 10 * time.Minute

	maxFehlerKoerper = 16 << 10
	maxFehlerText    = 300
)

var (
	regionPfad = regexp.MustCompile(`^/v1/lod/region/(-?[0-9]{1,9})/(-?[0-9]{1,9})$`)
	sinceWert  = regexp.MustCompile(`^[0-9]{1,18}$`)
)

// antwortKopf: nur diese Header der Antwort des Koordinators gehen an die
// Mod weiter (X-Lod-* siehe erlaubterKopf).
var antwortKopf = []string{"Content-Type", "Content-Length", "ETag", "Retry-After"}

func erlaubterKopf(name string) bool {
	n := http.CanonicalHeaderKey(name)
	for _, k := range antwortKopf {
		if n == http.CanonicalHeaderKey(k) { // "ETag" wird zu "Etag"
			return true
		}
	}
	return strings.HasPrefix(n, "X-Lod-")
}

// Optionen für Neu.
type Optionen struct {
	// Aufloeser ordnet Serveradressen Gruppen zu (Pflicht).
	Aufloeser Aufloeser
	// Token: das Geheimnis; leer: zufällig (256 Bit). Nur für Tests.
	Token string
	// Logf: Protokoll (Standard: log.Printf). Bekommt nie Geheimnis oder
	// Identität.
	Logf func(format string, args ...any)
}

// Proxy ist der Weiterleiter (nur der HTTP-Handler; Listener und Datei
// gehören zu Dienst).
type Proxy struct {
	aufl  Aufloeser
	hash  [sha256.Size]byte // Hash des Geheimnisses (Vergleich in fester Länge)
	slots chan struct{}
	logf  func(string, ...any)

	hostOK func(host string) bool // gesetzt von Dienst, sobald der Port feststeht
}

// Neu baut den Handler. Der Host-Header wird erst nach hostPort() geprüft;
// bis dahin lehnt der Handler alles mit 403 ab.
func Neu(opt Optionen) (*Proxy, string, error) {
	if opt.Aufloeser == nil {
		return nil, "", errors.New("lodproxy: kein Aufloeser")
	}
	tok := opt.Token
	if tok == "" {
		b := make([]byte, tokenBytes)
		if _, err := rand.Read(b); err != nil {
			return nil, "", fmt.Errorf("lodproxy: kein Zufall für das Geheimnis: %w", err)
		}
		tok = hex.EncodeToString(b)
	}
	logf := opt.Logf
	if logf == nil {
		logf = log.Printf
	}
	return &Proxy{
		aufl:  opt.Aufloeser,
		hash:  sha256.Sum256([]byte(tok)),
		slots: make(chan struct{}, MaxGleichzeitig),
		logf:  logf,
	}, tok, nil
}

// hostPort legt fest, welche Host-Header gelten: 127.0.0.1:port und
// localhost:port (Groß/Klein egal), nichts sonst.
func (p *Proxy) hostPort(port int) {
	a := strings.ToLower("127.0.0.1:" + strconv.Itoa(port))
	b := strings.ToLower("localhost:" + strconv.Itoa(port))
	p.hostOK = func(h string) bool {
		h = strings.ToLower(h)
		return h == a || h == b
	}
}

type fehlerAntwort struct {
	Error string `json:"error"`
}

func (p *Proxy) fehler(w http.ResponseWriter, status int, text string) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(fehlerAntwort{Error: text})
}

// ServeHTTP prüft in dieser Reihenfolge: Host, Browser-Herkunft, Geheimnis
// (vorher gibt der Dienst nichts über sich preis), Methode, Pfad, Abfrage,
// Serveradresse, Gleichzeitigkeit. Erst dann geht eine Anfrage zum
// Koordinator.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// (b) Host: nur 127.0.0.1:<port> / localhost:<port> (DNS-Rebinding).
	if p.hostOK == nil || !p.hostOK(r.Host) {
		p.fehler(w, http.StatusForbidden, "falscher Host")
		return
	}
	if !loopback(r.RemoteAddr) {
		p.fehler(w, http.StatusForbidden, "nur lokal")
		return
	}
	// (c) Browser: Origin vorhanden und nicht leer, oder Sec-Fetch-Site: nie.
	for _, o := range r.Header.Values("Origin") {
		if o != "" {
			p.fehler(w, http.StatusForbidden, "Browser-Anfragen sind nicht erlaubt")
			return
		}
	}
	if len(r.Header.Values("Sec-Fetch-Site")) > 0 {
		p.fehler(w, http.StatusForbidden, "Browser-Anfragen sind nicht erlaubt")
		return
	}
	// (a) Geheimnis: genau ein Header, konstantzeitiger Vergleich.
	if !p.tokenOK(r.Header.Values(HeaderToken)) {
		p.fehler(w, http.StatusUnauthorized, "Geheimnis fehlt oder ist falsch")
		return
	}
	// (d) Methode, Größen, Pfad.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		p.fehler(w, http.StatusMethodNotAllowed, "nur GET und HEAD")
		return
	}
	if len(r.RequestURI) > maxURI {
		p.fehler(w, http.StatusRequestURITooLong, "Adresse zu lang")
		return
	}
	if len(r.Header) > maxHeaderZahl {
		p.fehler(w, http.StatusRequestHeaderFieldsTooLarge, "zu viele Header")
		return
	}
	if r.ContentLength > 0 || len(r.TransferEncoding) > 0 {
		p.fehler(w, http.StatusBadRequest, "kein Körper erlaubt")
		return
	}
	path := r.URL.Path
	if r.URL.RawPath != "" || r.URL.Opaque != "" || r.URL.Fragment != "" {
		p.fehler(w, http.StatusNotFound, "unbekannter Pfad")
		return
	}
	switch {
	case path == "/v1/lod/stand":
	case regionPfad.MatchString(path):
	default:
		p.fehler(w, http.StatusNotFound, "unbekannter Pfad")
		return
	}
	var since string
	query := url.Values{}
	for k, vs := range r.URL.Query() {
		switch {
		case k == "welt": // die Welt bestimmt der Starter, nicht die Mod
		case k == "since" && path != "/v1/lod/stand":
			if len(vs) != 1 || !sinceWert.MatchString(vs[0]) {
				p.fehler(w, http.StatusBadRequest, "ungültiger Wert für since (nur Ziffern)")
				return
			}
			since = vs[0]
		default:
			p.fehler(w, http.StatusBadRequest, "unbekannter Parameter")
			return
		}
	}
	if since != "" {
		query.Set("since", since)
	}
	// Serveradresse -> Gruppe -> aktive Welt.
	adressen := r.Header.Values(HeaderServer)
	if len(adressen) != 1 || adressen[0] == "" {
		p.fehler(w, http.StatusBadRequest, "Header "+HeaderServer+" fehlt (die Minecraft-Adresse des Servers)")
		return
	}
	if !utf8.ValidString(adressen[0]) || len(adressen[0]) > maxAdresse {
		p.fehler(w, http.StatusBadRequest, "Serveradresse ungültig")
		return
	}
	// (e) Gleichzeitigkeit.
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	default:
		w.Header().Set("Retry-After", "1")
		p.fehler(w, http.StatusTooManyRequests, "zu viele gleichzeitige Anfragen – bitte einen Moment warten")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), gesamtTimeout)
	defer cancel()
	ziel, err := p.aufl.Aufloesen(ctx, adressen[0])
	switch {
	case errors.Is(err, ErrUnbekannt):
		p.fehler(w, http.StatusNotFound, "Zu dieser Serveradresse gibt es keine eingerichtete Wanderwelt-Gruppe.")
		return
	case err != nil:
		p.fehler(w, http.StatusServiceUnavailable, "Der Koordinator der Gruppe ist gerade nicht erreichbar.")
		return
	}
	if ziel.Welt != "" {
		query.Set("welt", ziel.Welt)
	}
	p.weiterleiten(ctx, cancel, w, r.Method, path, query, ziel)
}

// tokenOK: genau ein Header mit dem richtigen Geheimnis. Verglichen werden
// die Hashes (feste Länge) in konstanter Zeit.
func (p *Proxy) tokenOK(vals []string) bool {
	if len(vals) != 1 {
		return false
	}
	h := sha256.Sum256([]byte(vals[0]))
	return subtle.ConstantTimeCompare(h[:], p.hash[:]) == 1
}

func loopback(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// weiterleiten schickt die Anfrage zum Koordinator und streamt die Antwort.
func (p *Proxy) weiterleiten(ctx context.Context, cancel context.CancelFunc, w http.ResponseWriter, method, path string, query url.Values, ziel Ziel) {
	// Wartet der Koordinator zu lange auf den Kopf: abbrechen. Danach wacht
	// der Leerlauf-Wächter über den Strom.
	kopfTimer := time.AfterFunc(kopfTimeout, cancel)
	resp, err := ziel.Client.Lod(ctx, method, path, query)
	kopfTimer.Stop()
	if err != nil {
		if ctx.Err() != nil {
			// Der Client ist gegangen (dann geht die Antwort ins Leere) oder
			// der Koordinator war zu langsam.
			p.fehler(w, http.StatusGatewayTimeout, "Der Koordinator hat nicht rechtzeitig geantwortet.")
			return
		}
		p.logf("LOD-Weiterleiter: Koordinator nicht erreichbar (%s)", fehlerArt(err))
		p.fehler(w, http.StatusBadGateway, "Der Koordinator ist nicht erreichbar.")
		return
	}
	defer resp.Body.Close()

	switch sc := resp.StatusCode; {
	case sc == http.StatusOK || sc == http.StatusNoContent:
		p.strom(ctx, cancel, w, method, resp)
	case sc == http.StatusUnauthorized:
		// Die Anmeldung des Starters beim Koordinator (tunneld) ist ungültig.
		// Nicht als 401 weiterreichen: 401 heißt hier "falsches Geheimnis".
		p.logf("LOD-Weiterleiter: der Koordinator lehnt die Anmeldung des Starters ab (401)")
		p.fehler(w, http.StatusBadGateway, "Der Koordinator hat die Anmeldung des Starters abgelehnt.")
	case sc == http.StatusBadRequest, sc == http.StatusForbidden, sc == http.StatusNotFound,
		sc == http.StatusTooManyRequests, sc == http.StatusServiceUnavailable, sc == http.StatusGatewayTimeout,
		sc == http.StatusBadGateway, sc == http.StatusInternalServerError:
		if ra := resp.Header.Get("Retry-After"); ra != "" && erlaubterKopf("Retry-After") && kurzerWert(ra) {
			w.Header().Set("Retry-After", ra)
		}
		p.fehler(w, sc, fehlerText(resp))
	default:
		p.logf("LOD-Weiterleiter: unerwartete Antwort des Koordinators (%d)", sc)
		p.fehler(w, http.StatusBadGateway, "Unerwartete Antwort des Koordinators.")
	}
}

func kurzerWert(s string) bool { return len(s) <= 40 && !strings.ContainsAny(s, "\r\n") }

// fehlerArt nennt eine Fehlerart ohne Adresse oder Zugangsdaten für das Log.
func fehlerArt(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "Zeitüberschreitung"
	case errors.As(err, &ne) && ne.Timeout():
		return "Zeitüberschreitung"
	case errors.Is(err, context.Canceled):
		return "abgebrochen"
	}
	return "Netzfehler"
}

// fehlerText holt den Text aus {"error":"…"} der Antwort (begrenzt, gültiges
// UTF-8 ohne Steuerzeichen); sonst ein Standardtext zum Status.
func fehlerText(resp *http.Response) string {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxFehlerKoerper))
	var e fehlerAntwort
	if json.Unmarshal(b, &e) == nil && e.Error != "" {
		t := strings.Map(func(r rune) rune {
			if r < ' ' || r == 0x7f {
				return -1
			}
			return r
		}, strings.ToValidUTF8(e.Error, "?"))
		if len(t) > maxFehlerText {
			t = t[:maxFehlerText]
			for len(t) > 0 && !utf8.ValidString(t) {
				t = t[:len(t)-1]
			}
			t += " …"
		}
		if t != "" {
			return t
		}
	}
	return http.StatusText(resp.StatusCode)
}

// strom gibt eine erfolgreiche Antwort weiter: Whitelist-Header, Körper in
// Stücken (nie ganz im Speicher), Zeitgrenze für Leerlauf in beide
// Richtungen. Bricht der Strom nach dem Kopf ab, wird die Verbindung zur Mod
// hart beendet, damit sie die Antwort nicht für vollständig hält.
func (p *Proxy) strom(ctx context.Context, cancel context.CancelFunc, w http.ResponseWriter, method string, resp *http.Response) {
	h := w.Header()
	for k, vs := range resp.Header {
		if !erlaubterKopf(k) {
			continue
		}
		for _, v := range vs {
			if kurzerWert(v) {
				h.Add(k, v)
			}
		}
	}
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(resp.StatusCode)
	if method == http.MethodHead || resp.StatusCode == http.StatusNoContent {
		return
	}
	rc := http.NewResponseController(w)
	// Wächter: nichts gelesen in leerlaufTimeout -> Koordinator-Anfrage abbrechen.
	wacht := time.AfterFunc(leerlaufTimeout, cancel)
	defer wacht.Stop()
	buf := make([]byte, 32<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			wacht.Reset(leerlaufTimeout)
			// Schreibfrist je Stück (die Mod darf langsam lesen, aber nicht stehen).
			_ = rc.SetWriteDeadline(time.Now().Add(leerlaufTimeout))
			if _, werr := w.Write(buf[:n]); werr != nil {
				return // Client weg: ctx/cancel beendet den Koordinator-Abruf
			}
			_ = rc.Flush() // nichts zurückhalten: auch kleine Stücke gehen sofort weiter
		}
		if rerr == io.EOF {
			return
		}
		if rerr != nil {
			if ctx.Err() == nil {
				p.logf("LOD-Weiterleiter: Strom vom Koordinator abgebrochen (%s)", fehlerArt(rerr))
			}
			// Nach dem Kopf gibt es keinen Fehlerstatus mehr: Verbindung kappen.
			panic(http.ErrAbortHandler)
		}
	}
}

// Dienst ist der laufende Weiterleiter: Listener auf 127.0.0.1, Handler und
// die Datei für die Mod.
type Dienst struct {
	proxy *Proxy
	srv   *http.Server
	ln    net.Listener
	datei *dateiSchreiber
	aufl  Aufloeser
	token string
	port  int
	pid   int
	logf  func(string, ...any)

	cancel context.CancelFunc
	wg     sync.WaitGroup
	once   sync.Once
}

// DienstOptionen für Starten.
type DienstOptionen struct {
	Aufloeser Aufloeser
	// Datei: Pfad der Datei für die Mod (Standard: DateiPfad()).
	Datei string
	// Token: nur für Tests (Standard: zufällig).
	Token string
	// Logf: Standard log.Printf.
	Logf func(string, ...any)
	// Aktualisierung: Abstand der regelmäßigen Abfrage der Gruppen (Standard
	// 2 Minuten); nur wirksam, wenn Aufloeser ein *Gruppenquelle ist.
	Aktualisierung time.Duration
}

// Starten öffnet 127.0.0.1:<freier Port>, schreibt die Datei und bedient
// Anfragen, bis Beenden gerufen wird. Scheitert das Schreiben der Datei,
// scheitert der Start (ohne Datei findet die Mod den Dienst nicht).
func Starten(opt DienstOptionen) (*Dienst, error) {
	p, tok, err := Neu(Optionen{Aufloeser: opt.Aufloeser, Token: opt.Token, Logf: opt.Logf})
	if err != nil {
		return nil, err
	}
	// Nur IPv4-Loopback, nie ein anderes Interface.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("lodproxy: Port: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	p.hostPort(port)
	logf := opt.Logf
	if logf == nil {
		logf = log.Printf
	}
	pfad := opt.Datei
	if pfad == "" {
		pfad = DateiPfad()
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &Dienst{
		proxy: p, ln: ln, aufl: opt.Aufloeser, token: tok, port: port, pid: os.Getpid(), logf: logf, cancel: cancel,
		datei: &dateiSchreiber{pfad: pfad},
		srv: &http.Server{
			Handler:           p,
			ReadHeaderTimeout: readHeaderTimeout,
			// Kein ReadTimeout: Die Anfrage hat keinen Körper, und eine Frist
			// auf der Verbindung würde später die Anfrage-Kontexte lang
			// laufender Antworten abbrechen.
			IdleTimeout:    idleTimeout,
			MaxHeaderBytes: maxHeaderBytes,
			ErrorLog:       log.New(io.Discard, "", 0),
		},
	}
	if gq, ok := opt.Aufloeser.(*Gruppenquelle); ok {
		gq.Geaendert = d.dateiAktualisieren
	}
	if err := d.dateiSchreiben(); err != nil {
		ln.Close()
		cancel()
		return nil, fmt.Errorf("lodproxy: Datei %s: %w", pfad, err)
	}
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		if err := d.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logf("LOD-Weiterleiter beendet: %v", err)
		}
	}()
	if gq, ok := opt.Aufloeser.(*Gruppenquelle); ok {
		iv := opt.Aktualisierung
		if iv <= 0 {
			iv = 2 * time.Minute
		}
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			gq.AlleAktualisieren(ctx)
			t := time.NewTicker(iv)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					gq.AlleAktualisieren(ctx)
				}
			}
		}()
	}
	logf("LOD-Weiterleiter für die Mod: 127.0.0.1:%d", port)
	return d, nil
}

// Port ist der Port des Weiterleiters.
func (d *Dienst) Port() int { return d.port }

// Token ist das Geheimnis (nur für Tests und die Datei; nie loggen).
func (d *Dienst) Token() string { return d.token }

// Datei ist der Pfad der Datei für die Mod.
func (d *Dienst) Datei() string { return d.datei.pfad }

func (d *Dienst) dateiSchreiben() error {
	return d.datei.schreiben(Datei{
		Version: DateiVersion, Laeuft: true, Port: d.port, Token: d.token, PID: d.pid, Gruppen: d.aufl.Gruppen(),
	})
}

// dateiAktualisieren schreibt die Datei neu, falls sich die Gruppen geändert
// haben (Fehler nur ins Log, ohne Inhalt).
func (d *Dienst) dateiAktualisieren() {
	if err := d.dateiSchreiben(); err != nil {
		d.logf("LOD-Weiterleiter: Datei nicht aktualisiert: %v", err)
	}
}

// Beenden hält den Dienst an und löscht die Datei (gelingt das nicht, wird
// sie als ungültig markiert: laeuft false, ohne Port und Geheimnis).
func (d *Dienst) Beenden() {
	d.once.Do(func() {
		d.cancel()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := d.srv.Shutdown(ctx); err != nil {
			d.srv.Close()
		}
		d.wg.Wait()
		if err := d.datei.entfernen(d.pid); err != nil {
			d.logf("LOD-Weiterleiter: Datei nicht entfernt: %v", err)
		}
	})
}
