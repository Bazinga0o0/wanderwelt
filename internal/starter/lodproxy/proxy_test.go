package lodproxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

const (
	testBearer = "starter-bearer-GEHEIM-4711"
	testEmail  = "spieler.geheim@example.invalid"
)

// koord ist ein Koordinator-Ersatz: prüft die Anmeldung des Starters (Bearer
// und Identitäts-Header wie bei tunneld) und zeichnet die LOD-Anfragen auf.
type koord struct {
	*httptest.Server
	adresse string
	welten  []api.GroupWorld
	laufend string
	lan     string // LanAddress im Status ("": keine)

	mu     sync.Mutex
	lod    []*http.Request // nur Pfad, Abfrage und Header
	status int             // Anzahl /v1/status
	// lodFn bedient die LOD-Endpunkte; nil: Standardantwort.
	lodFn http.HandlerFunc
}

func neuerKoord(t *testing.T, adresse string, welten ...string) *koord {
	t.Helper()
	k := &koord{adresse: adresse}
	for _, w := range welten {
		k.welten = append(k.welten, api.GroupWorld{ID: w, Name: "Welt " + w})
	}
	k.Server = httptest.NewServer(http.HandlerFunc(k.handle))
	t.Cleanup(k.Close)
	return k
}

func (k *koord) handle(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+testBearer || r.Header.Get("X-Tunnel-Account-Email") != testEmail {
		http.Error(w, `{"error":"keine Anmeldung"}`, http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/v1/status" {
		k.mu.Lock()
		k.status++
		st := api.Status{MinecraftAddress: k.adresse, LanAddress: k.lan, Worlds: k.welten, RunningWorld: k.laufend}
		k.mu.Unlock()
		json.NewEncoder(w).Encode(st)
		return
	}
	cp := r.Clone(context.Background())
	k.mu.Lock()
	k.lod = append(k.lod, cp)
	fn := k.lodFn
	k.mu.Unlock()
	if fn != nil {
		fn(w, r)
		return
	}
	switch {
	case r.URL.Path == "/v1/lod/stand":
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Lod-Generation", "7")
		fmt.Fprint(w, `{"generation":7,"epoche":"e1","mc_version":"26.2","data_version":4903,"regionen":[]}`)
	case strings.HasPrefix(r.URL.Path, "/v1/lod/region/"):
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("ETag", `"abc"`)
		w.Write([]byte("regionsdaten"))
	default:
		http.NotFound(w, r)
	}
}

func (k *koord) lodAnfragen() []*http.Request {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]*http.Request(nil), k.lod...)
}

func (k *koord) setze(f func(k *koord)) {
	k.mu.Lock()
	defer k.mu.Unlock()
	f(k)
}

func (k *koord) eintrag(id string) group.Entry {
	return group.Entry{ID: id, Group: &group.Group{
		Coordinator: k.URL, Token: testBearer, DevIdentityEmail: testEmail,
	}}
}

// umgebung ist ein laufender Weiterleiter mit Gruppen und Logsammlung.
type umgebung struct {
	d    *Dienst
	q    *Gruppenquelle
	hc   *http.Client
	base string
	logs *logSammlung

	gmu    sync.Mutex
	gruppe map[string]*koord
}

func (u *umgebung) fuegeHinzu(id string, k *koord) {
	u.gmu.Lock()
	defer u.gmu.Unlock()
	u.gruppe[id] = k
}

// uhrVor stellt die Uhr der Gruppenzuordnung um d vor (Zwischenspeicher läuft ab).
func (u *umgebung) uhrVor(d time.Duration) {
	u.q.mu.Lock()
	defer u.q.mu.Unlock()
	jetzt := time.Now().Add(d)
	u.q.Jetzt = func() time.Time { return jetzt }
}

type logSammlung struct {
	mu    sync.Mutex
	zeile []string
}

func (l *logSammlung) logf(f string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.zeile = append(l.zeile, fmt.Sprintf(f, a...))
}

func (l *logSammlung) alles() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.zeile, "\n")
}

// starte baut den Dienst mit den Gruppen (Kennung -> Koordinator).
func starte(t *testing.T, gruppen map[string]*koord, gewaehlt map[string]string) *umgebung {
	t.Helper()
	logs := &logSammlung{}
	u := &umgebung{logs: logs, gruppe: gruppen}
	q := &Gruppenquelle{
		Liste: func() []group.Entry {
			u.gmu.Lock()
			defer u.gmu.Unlock()
			var out []group.Entry
			for id, k := range gruppen {
				out = append(out, k.eintrag(id))
			}
			return out
		},
		Gewaehlt: func(id string) string { return gewaehlt[id] },
	}
	d, err := Starten(DienstOptionen{
		Aufloeser: q, Datei: filepath.Join(t.TempDir(), DateiName), Logf: logs.logf,
		Aktualisierung: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Beenden)
	u.d, u.q = d, q
	u.hc = &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	u.base = "http://127.0.0.1:" + strconv.Itoa(d.Port())
	t.Cleanup(func() {
		// (f) Weder Geheimnis noch Identität noch Bearer des Starters stehen im Log.
		all := logs.alles()
		for _, geheim := range []string{d.Token(), testBearer, testEmail, "geheim"} {
			if strings.Contains(strings.ToLower(all), strings.ToLower(geheim)) {
				t.Errorf("Log enthält %q:\n%s", geheim, all)
			}
		}
	})
	return u
}

// eine ist die übliche Umgebung: eine Gruppe mc.one.example:15565, Welten w1, w2.
func eine(t *testing.T) (*umgebung, *koord) {
	k := neuerKoord(t, "mc.one.example:15565", "w1", "w2")
	return starte(t, map[string]*koord{"eins": k}, nil), k
}

const serverEins = "mc.one.example:15565"

// anfrage schickt eine Anfrage mit gültigem Geheimnis und Serveradresse; opts
// ändern sie.
func (u *umgebung) anfrage(t *testing.T, method, pfad string, opts ...func(*http.Request)) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, u.base+pfad, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(HeaderToken, u.d.Token())
	req.Header.Set(HeaderServer, serverEins)
	for _, o := range opts {
		o(req)
	}
	resp, err := u.hc.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, pfad, err)
	}
	return resp
}

func lies(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func erwarte(t *testing.T, resp *http.Response, status int) string {
	t.Helper()
	body := lies(t, resp)
	if resp.StatusCode != status {
		t.Fatalf("Status %d, erwartet %d (%s)", resp.StatusCode, status, body)
	}
	return body
}

func keineCORS(t *testing.T, resp *http.Response) {
	t.Helper()
	for k := range resp.Header {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Errorf("CORS-Header %s in der Antwort", k)
		}
	}
}

func rohAnfrage(t *testing.T, u *umgebung, zeilen string) string {
	t.Helper()
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(u.d.Port()), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(c, zeilen)
	b, _ := io.ReadAll(c)
	return string(b)
}

// ---- (a) Geheimnis ----

func TestGeheimnis(t *testing.T) {
	u, k := eine(t)
	cases := map[string]func(*http.Request){
		"ohne Header":    func(r *http.Request) { r.Header.Del(HeaderToken) },
		"falsch":         func(r *http.Request) { r.Header.Set(HeaderToken, "falsch") },
		"leer":           func(r *http.Request) { r.Header.Set(HeaderToken, "") },
		"nur Präfix":     func(r *http.Request) { r.Header.Set(HeaderToken, u.d.Token()[:40]) },
		"Token + Zusatz": func(r *http.Request) { r.Header.Set(HeaderToken, u.d.Token()+"x") },
		"zweimal":        func(r *http.Request) { r.Header.Add(HeaderToken, u.d.Token()) },
		"als Bearer":     func(r *http.Request) { r.Header.Del(HeaderToken); r.Header.Set("Authorization", "Bearer "+u.d.Token()) },
		"als Query": func(r *http.Request) {
			r.Header.Del(HeaderToken)
			r.URL.RawQuery = "token=" + u.d.Token()
		},
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			resp := u.anfrage(t, "GET", "/v1/lod/stand", mod)
			erwarte(t, resp, http.StatusUnauthorized)
			keineCORS(t, resp)
		})
	}
	if n := len(k.lodAnfragen()); n != 0 {
		t.Fatalf("Koordinator bekam %d Anfragen trotz falschem Geheimnis", n)
	}
	// Richtig.
	body := erwarte(t, u.anfrage(t, "GET", "/v1/lod/stand"), http.StatusOK)
	if !strings.Contains(body, `"generation":7`) {
		t.Fatalf("Antwort: %s", body)
	}
	// Vor dem Geheimnis verrät der Dienst nichts: auch ein unbekannter Pfad und
	// eine falsche Methode ergeben ohne Geheimnis 401.
	for _, c := range []struct{ m, p string }{{"GET", "/nichts"}, {"POST", "/v1/lod/stand"}, {"GET", "/v1/me"}} {
		erwarte(t, u.anfrage(t, c.m, c.p, func(r *http.Request) { r.Header.Del(HeaderToken) }), http.StatusUnauthorized)
	}
}

func TestGeheimnisZufaelligUndLang(t *testing.T) {
	a, _ := eine(t)
	b, _ := eine(t)
	if len(a.d.Token()) < 64 || len(b.d.Token()) < 64 { // 32 Byte hex = 256 Bit
		t.Fatalf("Geheimnis zu kurz: %d", len(a.d.Token()))
	}
	if a.d.Token() == b.d.Token() {
		t.Fatal("zwei Starts mit demselben Geheimnis")
	}
}

// ---- (b) Host (DNS-Rebinding) ----

func TestHost(t *testing.T) {
	u, k := eine(t)
	port := strconv.Itoa(u.d.Port())
	other := strconv.Itoa(u.d.Port() + 1)
	ok := []string{"127.0.0.1:" + port, "localhost:" + port, "LOCALHOST:" + port}
	for _, h := range ok {
		erwarte(t, u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) { r.Host = h }), http.StatusOK)
	}
	bad := []string{
		"evil.example:" + port, "evil.example", "127.0.0.1", "localhost", "127.0.0.1:" + other, "localhost:" + other,
		"[::1]:" + port, "127.0.0.2:" + port, "127.0.0.1.evil.example:" + port, "localhost.evil.example:" + port,
		"evil.example:" + port + "@127.0.0.1", "127.0.0.1:" + port + ".evil", "0.0.0.0:" + port, "1.2.3.4:" + port,
	}
	for _, h := range bad {
		resp := u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) { r.Host = h })
		erwarte(t, resp, http.StatusForbidden)
		keineCORS(t, resp)
	}
	// Auch mit richtigem Geheimnis, falschem Host: 403 vor allem anderen.
	// Ohne Host-Header (HTTP/1.0): 403.
	out := rohAnfrage(t, u, "GET /v1/lod/stand HTTP/1.0\r\n"+HeaderToken+": "+u.d.Token()+"\r\n"+HeaderServer+": "+serverEins+"\r\n\r\n")
	if !strings.HasPrefix(out, "HTTP/1.0 403") && !strings.HasPrefix(out, "HTTP/1.1 403") {
		t.Fatalf("ohne Host: %q", out)
	}
	if n := len(k.lodAnfragen()); n != len(ok) {
		t.Fatalf("Koordinator bekam %d Anfragen, erwartet %d", n, len(ok))
	}
}

// ---- (c) Browser ----

func TestOriginUndBrowser(t *testing.T) {
	u, k := eine(t)
	for _, o := range []string{"http://evil.example", "null", "http://127.0.0.1:" + strconv.Itoa(u.d.Port()), "x"} {
		resp := u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) { r.Header.Set("Origin", o) })
		erwarte(t, resp, http.StatusForbidden)
		keineCORS(t, resp)
	}
	// Origin mit Geheimnis in einer Preflight-Anfrage: keine CORS-Antwort.
	resp := u.anfrage(t, "OPTIONS", "/v1/lod/stand", func(r *http.Request) {
		r.Header.Set("Origin", "http://evil.example")
		r.Header.Set("Access-Control-Request-Method", "GET")
		r.Header.Set("Access-Control-Request-Headers", HeaderToken)
	})
	erwarte(t, resp, http.StatusForbidden)
	keineCORS(t, resp)
	// Preflight ohne Origin, aber ohne Geheimnis (Browser schicken keins mit).
	resp = u.anfrage(t, "OPTIONS", "/v1/lod/stand", func(r *http.Request) { r.Header.Del(HeaderToken) })
	erwarte(t, resp, http.StatusUnauthorized)
	keineCORS(t, resp)
	// Sec-Fetch-Site (nur Browser setzen es).
	for _, v := range []string{"cross-site", "same-origin", "none"} {
		erwarte(t, u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", v) }), http.StatusForbidden)
	}
	// Leerer Origin-Header ist kein Browser: erlaubt.
	rohOK := rohAnfrage(t, u, "GET /v1/lod/stand HTTP/1.1\r\nHost: 127.0.0.1:"+strconv.Itoa(u.d.Port())+"\r\nOrigin: \r\n"+
		HeaderToken+": "+u.d.Token()+"\r\n"+HeaderServer+": "+serverEins+"\r\nConnection: close\r\n\r\n")
	if !strings.HasPrefix(rohOK, "HTTP/1.1 200") {
		t.Fatalf("leerer Origin: %q", rohOK)
	}
	// Erfolgsantworten tragen nie CORS-Header.
	resp = u.anfrage(t, "GET", "/v1/lod/stand")
	keineCORS(t, resp)
	erwarte(t, resp, http.StatusOK)
	if n := len(k.lodAnfragen()); n != 2 {
		t.Fatalf("Koordinator bekam %d Anfragen, erwartet 2", n)
	}
}

// ---- (d) Methoden und Pfade ----

func TestMethoden(t *testing.T) {
	u, k := eine(t)
	for _, m := range []string{"POST", "PUT", "DELETE", "PATCH", "OPTIONS", "TRACE", "CONNECT", "PROPFIND"} {
		resp := u.anfrage(t, m, "/v1/lod/stand")
		if resp.StatusCode != http.StatusMethodNotAllowed && resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: Status %d", m, resp.StatusCode)
		}
		if m != "CONNECT" && resp.Header.Get("Allow") != "GET, HEAD" {
			t.Errorf("%s: Allow %q", m, resp.Header.Get("Allow"))
		}
		lies(t, resp)
	}
	if n := len(k.lodAnfragen()); n != 0 {
		t.Fatalf("Koordinator bekam %d Anfragen mit falscher Methode", n)
	}
	// HEAD geht durch (ohne Körper).
	resp := u.anfrage(t, "HEAD", "/v1/lod/region/1/2")
	if resp.StatusCode != 200 || lies(t, resp) != "" {
		t.Fatalf("HEAD: %d", resp.StatusCode)
	}
	if rs := k.lodAnfragen(); len(rs) != 1 || rs[0].Method != "HEAD" {
		t.Fatalf("Koordinator sah %v", rs)
	}
	// Kein Körper erlaubt.
	req, _ := http.NewRequest("GET", u.base+"/v1/lod/stand", strings.NewReader("x"))
	req.Header.Set(HeaderToken, u.d.Token())
	req.Header.Set(HeaderServer, serverEins)
	r2, err := u.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	erwarte(t, r2, http.StatusBadRequest)
}

func TestPfadWhitelist(t *testing.T) {
	u, k := eine(t)
	nein := []string{
		"/", "/v1", "/v1/lod", "/v1/lod/", "/v1/me", "/v1/status", "/v1/members", "/v1/play", "/v1/generations",
		"/v1/lod/stand/", "/v1/lod/stand/x", "/v1/lod/standx", "/v1/lod/stand%2f", "/V1/lod/stand", "//v1/lod/stand",
		"/v1/lod/region", "/v1/lod/region/", "/v1/lod/region/1", "/v1/lod/region/1/", "/v1/lod/region/a/b",
		"/v1/lod/region/1/2/3", "/v1/lod/region/1/2/", "/v1/lod/region/--1/2", "/v1/lod/region/+1/2",
		"/v1/lod/region/1234567890/2", "/v1/lod/region/../me", "/v1/lod/region/1/2/../../../me",
		"/v1/lod/region/%31/2", "/v1/lod/region/1%2f2", "/v1/lod/region/1/2%2f..%2fme",
		"/v1/lod/region/1/2;x", "/v1/lod/region/1/2%00", "/v1/lod/../me", "/v1/lod/stand/../../me",
		"/v1/artifacts/x", "/healthz", "/ctl/commit",
	}
	for _, p := range nein {
		resp := u.anfrage(t, "GET", p)
		if resp.StatusCode != 404 && resp.StatusCode != 400 {
			t.Errorf("%s: Status %d (%s)", p, resp.StatusCode, lies(t, resp))
			continue
		}
		lies(t, resp)
	}
	// Rohe Pfade, die ein Client nicht normalisiert.
	for _, p := range []string{"/v1/lod/region/1/2/../../../me", "/v1/lod/stand/..%2f..%2fv1/me", "/v1/lod/region/1/2%2f..%2f..%2f..%2fme"} {
		out := rohAnfrage(t, u, "GET "+p+" HTTP/1.1\r\nHost: 127.0.0.1:"+strconv.Itoa(u.d.Port())+"\r\n"+HeaderToken+": "+u.d.Token()+"\r\n"+
			HeaderServer+": "+serverEins+"\r\nConnection: close\r\n\r\n")
		if !strings.HasPrefix(out, "HTTP/1.1 404") && !strings.HasPrefix(out, "HTTP/1.1 400") {
			t.Errorf("roh %s: %q", p, out)
		}
	}
	if n := len(k.lodAnfragen()); n != 0 {
		t.Fatalf("Koordinator bekam %d Anfragen für Pfade außerhalb der Whitelist: %v", n, k.lodAnfragen()[0].URL)
	}
	// Erlaubt (auch negative und große Koordinaten).
	for _, p := range []string{"/v1/lod/stand", "/v1/lod/region/0/0", "/v1/lod/region/-3/12", "/v1/lod/region/-123456789/987654321?since=0"} {
		erwarte(t, u.anfrage(t, "GET", p), http.StatusOK)
	}
}

func TestAbfrage(t *testing.T) {
	u, k := eine(t)
	for _, q := range []string{"?since=abc", "?since=", "?since=-1", "?since=1&since=2", "?since=1.5", "?since=1e3", "?foo=bar",
		"?since=1&foo=bar", "?since=1234567890123456789012", "?since=1%00"} {
		resp := u.anfrage(t, "GET", "/v1/lod/region/1/2"+q)
		if resp.StatusCode != 400 {
			t.Errorf("%s: Status %d", q, resp.StatusCode)
		}
		lies(t, resp)
	}
	// since gehört nur zur Region, nicht zu /stand.
	erwarte(t, u.anfrage(t, "GET", "/v1/lod/stand?since=1"), http.StatusBadRequest)
	if n := len(k.lodAnfragen()); n != 0 {
		t.Fatalf("Koordinator bekam %d Anfragen mit ungültiger Abfrage", n)
	}
	// welt der Mod wird ignoriert; der Starter setzt die eigene.
	erwarte(t, u.anfrage(t, "GET", "/v1/lod/region/1/2?since=99&welt=w9"), http.StatusOK)
	r := k.lodAnfragen()[0]
	if got := r.URL.Query(); got.Get("since") != "99" || got.Get("welt") != "w1" || len(got["welt"]) != 1 || len(got) != 2 {
		t.Fatalf("Abfrage am Koordinator: %v", r.URL.RawQuery)
	}
}

func TestGroessenlimits(t *testing.T) {
	u, k := eine(t)
	port := strconv.Itoa(u.d.Port())
	// Große Header (Cookie): zurückgewiesen, bevor der Handler läuft.
	out := rohAnfrage(t, u, "GET /v1/lod/stand HTTP/1.1\r\nHost: 127.0.0.1:"+port+"\r\nCookie: "+strings.Repeat("a", 20000)+"\r\n\r\n")
	if !strings.HasPrefix(out, "HTTP/1.1 431") {
		t.Fatalf("großer Header: %.40q", out)
	}
	// Lange Anfragezeile.
	resp := u.anfrage(t, "GET", "/v1/lod/region/1/2?since="+strings.Repeat("1", 400))
	if resp.StatusCode != http.StatusRequestURITooLong && resp.StatusCode != 431 {
		t.Fatalf("lange URI: %d", resp.StatusCode)
	}
	lies(t, resp)
	// Viele kleine Header.
	resp = u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) {
		for i := range 60 {
			r.Header.Set("X-Zusatz-"+strconv.Itoa(i), "1")
		}
	})
	if resp.StatusCode != 431 {
		t.Fatalf("viele Header: %d", resp.StatusCode)
	}
	lies(t, resp)
	// Lange Serveradresse.
	resp = u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) { r.Header.Set(HeaderServer, strings.Repeat("a", 400)) })
	erwarte(t, resp, http.StatusBadRequest)
	if n := len(k.lodAnfragen()); n != 0 {
		t.Fatalf("Koordinator bekam %d Anfragen", n)
	}
}

// ---- Gruppenzuordnung ----

func TestGruppenZuordnung(t *testing.T) {
	k1 := neuerKoord(t, "mc.one.example:15565", "w1", "w2")
	k2 := neuerKoord(t, "Mc.Two.Example", "w1") // ohne Port: 25565
	k3 := neuerKoord(t, "mc.one.example:15566") // gleicher Host, anderer Port, keine Weltliste
	k1.setze(func(k *koord) { k.laufend = "w2" })
	u := starte(t, map[string]*koord{"a": k1, "b": k2, "c": k3}, nil)

	holen := func(server string, mod ...func(*http.Request)) *http.Response {
		return u.anfrage(t, "GET", "/v1/lod/stand", append([]func(*http.Request){func(r *http.Request) { r.Header.Set(HeaderServer, server) }}, mod...)...)
	}
	gehe := map[string]*koord{
		"mc.one.example:15565":   k1,
		"MC.ONE.EXAMPLE:15565":   k1,
		"mc.one.example.:15565":  k1,
		" mc.one.example:15565 ": k1,
		"mc.one.example:15566":   k3,
		"mc.two.example":         k2,
		"mc.two.example:25565":   k2,
		"MC.TWO.EXAMPLE.":        k2,
	}
	for server, soll := range gehe {
		before := len(soll.lodAnfragen())
		erwarte(t, holen(server), http.StatusOK)
		if len(soll.lodAnfragen()) != before+1 {
			t.Errorf("%q landete nicht bei der erwarteten Gruppe", server)
		}
	}
	for _, server := range []string{"mc.one.example", "mc.one.example:25565", "mc.one.example:15567", "mc.two.example:15565",
		"other.example:15565", "127.0.0.1:15565", "mc.one.example:0", "mc.one.example:99999", "mc.one.example:abc", "mc.one.example:",
		"mc.one.example/x", "user@mc.one.example:15565", "mc one"} {
		resp := holen(server)
		body := erwarte(t, resp, http.StatusNotFound)
		if !strings.Contains(body, "keine eingerichtete Wanderwelt-Gruppe") {
			t.Errorf("%q: Meldung %q", server, body)
		}
	}
	// Header fehlt / doppelt: 400.
	erwarte(t, holen("x", func(r *http.Request) { r.Header.Del(HeaderServer) }), http.StatusBadRequest)
	erwarte(t, holen("mc.one.example:15565", func(r *http.Request) { r.Header.Add(HeaderServer, "mc.two.example") }), http.StatusBadRequest)
	erwarte(t, holen(""), http.StatusBadRequest)
	// Welt: k1 hat Welten und eine laufende (w2), k2 keine Wahl -> erste, k3 hat keine Weltliste -> kein welt.
	last := func(k *koord) url.Values { rs := k.lodAnfragen(); return rs[len(rs)-1].URL.Query() }
	erwarte(t, holen("mc.one.example:15565"), 200)
	if w := last(k1)["welt"]; len(w) != 1 || w[0] != "w2" {
		t.Errorf("k1 welt=%v, erwartet w2 (laufend)", w)
	}
	erwarte(t, holen("mc.two.example"), 200)
	if w := last(k2)["welt"]; len(w) != 1 || w[0] != "w1" {
		t.Errorf("k2 welt=%v, erwartet w1", w)
	}
	erwarte(t, holen("mc.one.example:15566"), 200)
	if w, ok := last(k3)["welt"]; ok {
		t.Errorf("k3 (ohne Weltliste) bekam welt=%v", w)
	}
	// Auch eine welt der Mod gelangt nie zum Koordinator, selbst wenn der Starter keine eigene setzt.
	erwarte(t, holen("mc.one.example:15566", func(r *http.Request) { r.URL.RawQuery = "welt=w9" }), 200)
	if w, ok := last(k3)["welt"]; ok {
		t.Errorf("k3: welt der Mod wurde durchgereicht: %v", w)
	}
}

// Das Geheimnis wird als Ganzes verglichen: ein falsches, dessen SHA-256 mit denselben
// zwei Bytes beginnt, wird abgewiesen (Teilvergleiche des Hashs fielen sonst kaum auf).
func TestGeheimnisHashPraefix(t *testing.T) {
	u, k := eine(t)
	echt := sha256.Sum256([]byte(u.d.Token()))
	var falsch string
	for i := 0; ; i++ {
		c := fmt.Sprintf("kollision-%d", i)
		h := sha256.Sum256([]byte(c))
		if h[0] == echt[0] && h[1] == echt[1] {
			falsch = c
			break
		}
	}
	erwarte(t, u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) { r.Header.Set(HeaderToken, falsch) }), http.StatusUnauthorized)
	if n := len(k.lodAnfragen()); n != 0 {
		t.Fatalf("Koordinator bekam %d Anfragen", n)
	}
}

func TestAktiveWelt(t *testing.T) {
	st := &api.Status{Worlds: []api.GroupWorld{{ID: "w1"}, {ID: "w2"}, {ID: "w3"}}}
	cases := []struct {
		laufend, gewaehlt, want string
	}{
		{"", "", "w1"},
		{"", "w3", "w3"},
		{"w2", "w3", "w2"}, // laufende vor gewählter
		{"w9", "w3", "w3"}, // laufende unbekannt
		{"", "w9", "w1"},   // gewählte unbekannt
	}
	for _, c := range cases {
		st.RunningWorld = c.laufend
		if got := aktiveWelt(st, c.gewaehlt); got != c.want {
			t.Errorf("laufend %q gewählt %q: %q, erwartet %q", c.laufend, c.gewaehlt, got, c.want)
		}
	}
	if aktiveWelt(&api.Status{}, "w2") != "" || aktiveWelt(nil, "") != "" {
		t.Error("ohne Weltliste muss die Welt leer sein")
	}
}

func TestWeltFolgtDemStatus(t *testing.T) {
	k := neuerKoord(t, serverEins, "w1", "w2")
	gew := map[string]string{"eins": "w2"}
	u := starte(t, map[string]*koord{"eins": k}, gew)
	erwarte(t, u.anfrage(t, "GET", "/v1/lod/stand"), 200)
	if w := k.lodAnfragen()[0].URL.Query().Get("welt"); w != "w2" {
		t.Fatalf("gewählte Welt: %q", w)
	}
	// Jemand hostet w1: nach Ablauf der Frist gilt w1 (die Uhr wird vorgestellt).
	k.setze(func(k *koord) { k.laufend = "w1" })
	u.uhrVor(time.Minute)
	erwarte(t, u.anfrage(t, "GET", "/v1/lod/stand"), 200)
	rs := k.lodAnfragen()
	if w := rs[len(rs)-1].URL.Query().Get("welt"); w != "w1" {
		t.Fatalf("laufende Welt: %q", w)
	}
}

func TestUnbekannteAdresseFragtNichtDauerhaft(t *testing.T) {
	u, k := eine(t)
	k.mu.Lock()
	vorher := k.status
	k.mu.Unlock()
	for range 20 {
		erwarte(t, u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) { r.Header.Set(HeaderServer, "falsch.example:1") }), 404)
	}
	k.mu.Lock()
	nachher := k.status
	k.mu.Unlock()
	if nachher-vorher > 1 {
		t.Fatalf("%d Statusabfragen für 20 falsche Adressen", nachher-vorher)
	}
}

func TestGruppeNochNichtErreichbar(t *testing.T) {
	k := neuerKoord(t, serverEins, "w1")
	k.Close() // Koordinator ist weg
	u := starte(t, map[string]*koord{"eins": k}, nil)
	resp := u.anfrage(t, "GET", "/v1/lod/stand")
	erwarte(t, resp, http.StatusServiceUnavailable)
}

func TestNeueGruppeWirdGefunden(t *testing.T) {
	k1 := neuerKoord(t, "mc.one.example:15565", "w1")
	gruppen := map[string]*koord{"a": k1}
	u := starte(t, gruppen, nil)
	erwarte(t, u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) { r.Header.Set(HeaderServer, "mc.new.example:1") }), 404)
	// Eine Gruppe kommt hinzu (im Starter eingerichtet), Mindestabstand abgewartet.
	k2 := neuerKoord(t, "mc.new.example:1", "w1")
	u.fuegeHinzu("b", k2)
	u.uhrVor(time.Minute)
	erwarte(t, u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) { r.Header.Set(HeaderServer, "mc.new.example:1") }), 200)
	if len(k2.lodAnfragen()) != 1 {
		t.Fatal("neue Gruppe nicht angesprochen")
	}
}

func TestNormAdresse(t *testing.T) {
	gut := map[string]string{
		"mc.example":          "mc.example:25565",
		"MC.Example:15565":    "mc.example:15565",
		"mc.example.:1":       "mc.example:1",
		"mc.example..:65535":  "mc.example:65535",
		"1.2.3.4:25570":       "1.2.3.4:25570",
		"[::1]":               "[::1]:25565",
		"[::1]:25570":         "[::1]:25570",
		"::1":                 "[::1]:25565",
		"  mc.example:2 ":     "mc.example:2",
		"mc.example:0025":     "mc.example:25",
		"[2001:db8::1]:15565": "[2001:db8::1]:15565",
	}
	for in, want := range gut {
		if got, ok := normAdresse(in); !ok || got != want {
			t.Errorf("%q: %q %v, erwartet %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", " ", ":", ":1", "mc.example:", "mc.example:0", "mc.example:65536", "mc.example:-1", "mc.example:1x",
		"mc.example:1234567", "a/b", "a@b", "a b", "a?b", "a#b", "a\\b", "[::1", "[]", "[]:1", ".", "..:1", "\x00",
		strings.Repeat("a", 301)} {
		if got, ok := normAdresse(in); ok {
			t.Errorf("%q sollte ungültig sein, ergab %q", in, got)
		}
	}
}

// ---- Weiterleitung ----

func TestWeiterleitungStandUndRegion(t *testing.T) {
	u, k := eine(t)
	// Zufällige Binärdaten (3 MiB) als Region.
	data := make([]byte, 3<<20)
	for i := range data {
		data[i] = byte(i*7 + i>>8)
	}
	want := sha256.Sum256(data)
	k.setze(func(k *koord) {
		k.lodFn = func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/v1/lod/stand":
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Lod-Generation", "12")
				w.Header().Set("X-Lod-Epoche", "e9")
				w.Header().Set("ETag", `"g12"`)
				w.Header().Set("Set-Cookie", "sitzung=geheim")
				w.Header().Set("Server", "interner-koordinator")
				w.Header().Set("X-Interner-Kopf", "intern")
				w.Header().Set("Access-Control-Allow-Origin", "*")
				w.Header().Set("Location", "https://intern.example/")
				w.Header().Set("X-Tunnel-Account-Email", testEmail)
				w.Header().Set("Content-Length", "5")
				io.WriteString(w, "stand")
			default:
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Length", strconv.Itoa(len(data)))
				w.Header().Set("X-Lod-Generation", "12")
				w.Write(data)
			}
		}
	})
	resp := u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) {
		// Nichts vom Client geht weiter.
		r.Header.Set("Cookie", "browser=cookie")
		r.Header.Set("Authorization", "Bearer vom-client")
		r.Header.Set("X-Tunnel-Account-Email", "angreifer@example.invalid")
		r.Header.Set("X-Tunnel-Account-Id", "1")
		r.Header.Set("X-Forwarded-For", "6.6.6.6")
		r.Header.Set("If-None-Match", `"x"`)
		r.Header.Set("Accept-Encoding", "gzip")
	})
	if got := erwarte(t, resp, 200); got != "stand" {
		t.Fatalf("Körper %q", got)
	}
	// Antwortkopf: nur Whitelist.
	for k := range resp.Header {
		ck := http.CanonicalHeaderKey(k)
		switch {
		case ck == "Content-Type", ck == "Content-Length", ck == "Etag", ck == "Retry-After", strings.HasPrefix(ck, "X-Lod-"):
		case ck == "Cache-Control", ck == "X-Content-Type-Options", ck == "Date":
		default:
			t.Errorf("Antwort enthält Header %s: %v", ck, resp.Header[k])
		}
	}
	if resp.Header.Get("X-Lod-Generation") != "12" || resp.Header.Get("X-Lod-Epoche") != "e9" || resp.Header.Get("ETag") != `"g12"` ||
		resp.Header.Get("Content-Type") != "application/json" || resp.Header.Get("Content-Length") != "5" {
		t.Errorf("Whitelist-Header fehlen: %v", resp.Header)
	}
	// Koordinator sah genau die Anmeldung des Starters, nichts vom Client.
	r := k.lodAnfragen()[0]
	if r.Header.Get("Authorization") != "Bearer "+testBearer || r.Header.Get("X-Tunnel-Account-Email") != testEmail {
		t.Errorf("Anmeldung des Starters fehlt: %v", r.Header)
	}
	for _, h := range []string{"Cookie", "X-Tunnel-Account-Id", "X-Forwarded-For", "If-None-Match", HeaderToken, HeaderServer, "Origin"} {
		if r.Header.Get(h) != "" {
			t.Errorf("Koordinator bekam %s: %q", h, r.Header.Get(h))
		}
	}
	if len(r.Header.Values("Authorization")) != 1 || len(r.Header.Values("X-Tunnel-Account-Email")) != 1 {
		t.Errorf("Anmeldung mehrfach: %v", r.Header)
	}
	if r.Header.Get("Accept-Encoding") != "identity" {
		t.Errorf("Accept-Encoding %q", r.Header.Get("Accept-Encoding"))
	}
	if r.URL.Path != "/v1/lod/stand" || r.URL.Query().Get("welt") != "w1" {
		t.Errorf("URL am Koordinator: %s", r.URL)
	}

	// Region: Bytes unverändert, Abfrage weitergereicht.
	resp = u.anfrage(t, "GET", "/v1/lod/region/-4/17?since=1700000000")
	b := []byte(erwarte(t, resp, 200))
	if got := sha256.Sum256(b); got != want {
		t.Fatalf("Regionsdaten verändert (%d Bytes)", len(b))
	}
	if resp.Header.Get("Content-Length") != strconv.Itoa(len(data)) {
		t.Errorf("Content-Length %q", resp.Header.Get("Content-Length"))
	}
	r = k.lodAnfragen()[1]
	if r.URL.Path != "/v1/lod/region/-4/17" || r.URL.Query().Get("since") != "1700000000" || r.URL.Query().Get("welt") != "w1" {
		t.Errorf("URL am Koordinator: %s", r.URL)
	}
}

func TestFehlerAntworten(t *testing.T) {
	u, k := eine(t)
	umleitungsZiel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Umleitung wurde verfolgt (%v)", r.Header)
	}))
	defer umleitungsZiel.Close()
	cases := []struct {
		name string
		fn   http.HandlerFunc
		want int
		text string
		ra   string
	}{
		{"401 vom Koordinator wird 502", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"error":"Token ungültig"}`, 401)
		}, 502, "Anmeldung des Starters", ""},
		{"403 Nicht-Mitglied", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(403)
			io.WriteString(w, `{"error":"dieses Konto gehört nicht zur Gruppe"}`)
		}, 403, "gehört nicht zur Gruppe", ""},
		{"404 Region fehlt", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"diese Region gibt es im Stand nicht"}`)
		}, 404, "Region gibt es im Stand nicht", ""},
		{"429 mit Retry-After", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(429)
			io.WriteString(w, `{"error":"zu viele"}`)
		}, 429, "zu viele", "2"},
		{"503 Wartung", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(503)
			io.WriteString(w, `{"error":"Wartung"}`)
		}, 503, "Wartung", "60"},
		{"500 ohne JSON", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(500)
			io.WriteString(w, "<html>Stacktrace mit Pfad C:\\geheim</html>")
		}, 500, "Internal Server Error", ""},
		{"Steuerzeichen im Text", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"a\r\nSet-Cookie: x=1\u0000b"}`)
		}, 404, "aSet-Cookie: x=1b", ""},
		{"Umleitung wird nicht verfolgt", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, umleitungsZiel.URL, http.StatusFound)
		}, 502, "Unerwartete Antwort", ""},
		{"418", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(418) }, 502, "Unerwartete Antwort", ""},
		{"Retry-After mit Müll", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", strings.Repeat("9", 100))
			w.WriteHeader(503)
		}, 503, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k.setze(func(k *koord) { k.lodFn = c.fn })
			resp := u.anfrage(t, "GET", "/v1/lod/region/1/2")
			body := erwarte(t, resp, c.want)
			if !strings.Contains(body, c.text) {
				t.Errorf("Text %q enthält nicht %q", body, c.text)
			}
			if strings.Contains(body, "Stacktrace") || strings.Contains(body, "\r") {
				t.Errorf("Text des Koordinators ungefiltert: %q", body)
			}
			if resp.Header.Get("Retry-After") != c.ra {
				t.Errorf("Retry-After %q, erwartet %q", resp.Header.Get("Retry-After"), c.ra)
			}
			if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type %q", ct)
			}
			keineCORS(t, resp)
		})
	}
	// Koordinator nicht erreichbar.
	k.Close()
	resp := u.anfrage(t, "GET", "/v1/lod/region/1/2")
	erwarte(t, resp, http.StatusBadGateway)
}

// ---- (e) Streaming, Abbruch, Gleichzeitigkeit ----

func TestStreamingOhnePufferung(t *testing.T) {
	u, k := eine(t)
	frei := make(chan struct{})
	k.setze(func(k *koord) {
		k.lodFn = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(bytes.Repeat([]byte{1}, 1<<10)) // klein: ohne Flush bliebe es im Puffer des Weiterleiters
			w.(http.Flusher).Flush()
			select { // der Rest kommt erst, wenn der Client den Anfang gelesen hat
			case <-frei:
			case <-r.Context().Done():
				return
			}
			w.Write(bytes.Repeat([]byte{2}, 100<<10))
		}
	})
	resp := u.anfrage(t, "GET", "/v1/lod/region/1/2")
	defer resp.Body.Close()
	first := make([]byte, 1<<10)
	if _, err := io.ReadFull(resp.Body, first); err != nil {
		t.Fatalf("Anfang nicht angekommen, bevor der Koordinator fertig war: %v", err)
	}
	close(frei)
	rest, err := io.ReadAll(resp.Body)
	if err != nil || len(rest)+len(first) != 1<<10+100<<10 {
		t.Fatalf("Rest: %d Bytes, %v", len(rest), err)
	}
}

func TestAbbruchBeiVerbindungsendeDesClients(t *testing.T) {
	u, k := eine(t)
	beendet := make(chan struct{}, 2)
	entlassen := make(chan struct{}) // schlägt der Test fehl, endet der Handler trotzdem (sonst hängt das Aufräumen)
	t.Cleanup(func() { close(entlassen) })
	k.setze(func(k *koord) {
		k.lodFn = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(make([]byte, 10<<10))
			w.(http.Flusher).Flush()
			select { // endet nur, wenn der Weiterleiter die Anfrage abbricht
			case <-r.Context().Done():
			case <-entlassen:
			}
			beendet <- struct{}{}
		}
	})
	req, _ := http.NewRequest("GET", u.base+"/v1/lod/region/1/2", nil)
	req.Header.Set(HeaderToken, u.d.Token())
	req.Header.Set(HeaderServer, serverEins)
	ctx, cancel := context.WithCancel(context.Background())
	resp, err := u.hc.Do(req.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	io.ReadFull(resp.Body, make([]byte, 1024))
	cancel() // Client schließt die Verbindung
	resp.Body.Close()
	select {
	case <-beendet:
	case <-time.After(10 * time.Second):
		t.Fatal("der Weiterleiter hat die Anfrage an den Koordinator nach dem Verbindungsende des Clients nicht abgebrochen")
	}
	// Auch das Warten auf den Antwortkopf wird abgebrochen.
	k.setze(func(k *koord) {
		k.lodFn = func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-entlassen:
			}
			beendet <- struct{}{}
		}
	})
	ctx2, cancel2 := context.WithCancel(context.Background())
	go func() { time.Sleep(300 * time.Millisecond); cancel2() }()
	if _, err := u.hc.Do(req.Clone(ctx2)); err == nil {
		t.Fatal("Anfrage ohne Antwort ging durch")
	}
	select {
	case <-beendet:
	case <-time.After(10 * time.Second):
		t.Fatal("Warten auf den Antwortkopf wurde nicht abgebrochen")
	}
}

func TestStromAbbruchBeimKoordinator(t *testing.T) {
	for _, mitLaenge := range []bool{true, false} {
		t.Run(fmt.Sprintf("mit Content-Length %v", mitLaenge), func(t *testing.T) {
			stromAbbruch(t, mitLaenge)
		})
	}
}

func stromAbbruch(t *testing.T, mitLaenge bool) {
	u, k := eine(t)
	k.setze(func(k *koord) {
		k.lodFn = func(w http.ResponseWriter, r *http.Request) {
			if mitLaenge {
				w.Header().Set("Content-Length", strconv.Itoa(1<<20))
			}
			w.Write(make([]byte, 1000))
			w.(http.Flusher).Flush()
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close() // Strom reißt mitten ab
		}
	})
	req, _ := http.NewRequest("GET", u.base+"/v1/lod/region/1/2", nil)
	req.Header.Set(HeaderToken, u.d.Token())
	req.Header.Set(HeaderServer, serverEins)
	resp, err := u.hc.Do(req)
	if err != nil {
		return // Verbindung vor dem Kopf gekappt: auch gut (Netzfehler)
	}
	defer resp.Body.Close()
	n, err := io.Copy(io.Discard, resp.Body)
	if err == nil {
		t.Fatalf("abgeschnittene Antwort (%d Bytes) sieht für die Mod vollständig aus", n)
	}
}

func TestGleichzeitigkeit(t *testing.T) {
	u, k := eine(t)
	var mu sync.Mutex
	laeuft := 0
	frei := make(chan struct{})
	freigeben := sync.OnceFunc(func() { close(frei) })
	t.Cleanup(freigeben) // auch bei einem Fehlschlag enden die Handler
	angekommen := make(chan struct{}, 16)
	k.setze(func(k *koord) {
		k.lodFn = func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			laeuft++
			mu.Unlock()
			angekommen <- struct{}{}
			<-frei
			io.WriteString(w, "ok")
		}
	})
	var wg sync.WaitGroup
	status := make([]int, MaxGleichzeitig)
	for i := range MaxGleichzeitig {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp := u.anfrage(t, "GET", "/v1/lod/region/"+strconv.Itoa(i)+"/0")
			status[i] = resp.StatusCode
			lies(t, resp)
		}()
	}
	for range MaxGleichzeitig {
		select {
		case <-angekommen:
		case <-time.After(10 * time.Second):
			t.Fatal("die ersten Anfragen kamen nicht beim Koordinator an")
		}
	}
	// Die fünfte wird sofort abgewiesen, ohne den Koordinator zu belasten.
	resp := u.anfrage(t, "GET", "/v1/lod/region/9/9")
	erwarte(t, resp, http.StatusTooManyRequests)
	if resp.Header.Get("Retry-After") == "" {
		t.Error("kein Retry-After bei 429")
	}
	mu.Lock()
	if laeuft != MaxGleichzeitig {
		t.Errorf("Koordinator sah %d gleichzeitige Anfragen, erlaubt %d", laeuft, MaxGleichzeitig)
	}
	mu.Unlock()
	freigeben()
	wg.Wait()
	for i, s := range status {
		if s != 200 {
			t.Errorf("Anfrage %d: %d", i, s)
		}
	}
	// Die Plätze sind wieder frei.
	erwarte(t, u.anfrage(t, "GET", "/v1/lod/region/1/1"), 200)
}

func TestPlatzFreiNachFehlerUndAbbruch(t *testing.T) {
	u, k := eine(t)
	k.setze(func(k *koord) { k.lodFn = func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) } })
	for range 3 * MaxGleichzeitig { // würde bei einem Platzleck hängen bleiben
		resp := u.anfrage(t, "GET", "/v1/lod/region/1/1")
		if resp.StatusCode != 404 {
			t.Fatalf("Status %d", resp.StatusCode)
		}
		lies(t, resp)
	}
	for range 3 * MaxGleichzeitig {
		resp := u.anfrage(t, "GET", "/v1/lod/stand", func(r *http.Request) { r.Header.Set(HeaderServer, "falsch.example:1") })
		lies(t, resp)
	}
	k.setze(func(k *koord) { k.lodFn = nil })
	erwarte(t, u.anfrage(t, "GET", "/v1/lod/stand"), 200)
}

// ---- Listener ----

func TestNurLoopback(t *testing.T) {
	u, _ := eine(t)
	a := u.d.ln.Addr().(*net.TCPAddr)
	if !a.IP.Equal(net.IPv4(127, 0, 0, 1)) || a.Port == 0 {
		t.Fatalf("Listener auf %v", a)
	}
}

func TestBeendenSchliesstPort(t *testing.T) {
	u, _ := eine(t)
	port := u.d.Port()
	u.d.Beenden()
	u.d.Beenden() // zweimal ist harmlos
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second)
	if err == nil {
		c.Close()
		t.Fatal("Port nach Beenden noch offen")
	}
}
