// Package lod liefert Chunks der Oberwelt aus dem neuesten Stand für ferne
// LODs (lodsync, Protokoll siehe mods/lodsync/README.md). Spieler mit Distant Horizons holen die
// Fernsicht per Client-Mod vom Koordinator statt vom Host-PC.
//
//	GET /v1/lod/stand
//	GET /v1/lod/region/{x}/{z}?since=<unix-sekunden>
//
// Die Regionsdateien setzt der Dienst aus den Rezepten des Head-Stands zusammen
// (karte.Zusammensetzen, wie die Karte) und hält sie auf der Platte (cache.go,
// begrenzt, LRU). Kopf und Datensätze der .mca werden über Datei-Offsets
// gelesen, nie ganz in den Speicher: Je Antwort liegen höchstens der Kopf
// (8 KiB), ein Chunk-Datensatz (unter 1 MiB) und ein Schreibpuffer im RAM.
// Die Chunks gehen unverändert (komprimiert, wie in der .mca) hinaus.
//
// Der Dienst ist reine Auslieferung: Er schreibt nichts in den Speicher und
// nichts in die Welt, nur in seinen Cache-Ordner.
package lod

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/karte"
)

// Quelle ist der Speicher, aus dem ausgeliefert wird (*store.Store).
type Quelle interface {
	karte.Blobs
	// HeadRefOf: Weltkennung des Speichers und Head-Nummer der Welt mit der
	// Kennung der Gruppe ("" : die erste); HeadGenOf: dazu der Stand.
	HeadRefOf(world string) (worldID string, n int64)
	HeadGenOf(world string) (worldID string, gen *api.Generation, err error)
}

// Standardwerte und Grenzen.
const (
	StandardMaxGesamt   = 8
	StandardMaxJeKonto  = 3
	StandardMaxBytes    = int64(2) << 30
	standardBauFrist    = 2 * time.Minute
	standardAntwort     = 5 * time.Minute
	standardSchreibFrst = 30 * time.Second
	levelDatei          = "level.dat"
	maxLevelDatei       = 4 << 20

	// maxRegionKoordinate: darüber läge die Chunk-Koordinate (×32) außerhalb von int32.
	maxRegionKoordinate = 1<<31/32 - 1
	// maxSinceZiffern: so viele Ziffern hat since höchstens.
	maxSinceZiffern = 12
)

// Optionen bestimmt einen Dienst.
type Optionen struct {
	// Verzeichnis: Ordner des Caches (wird angelegt). MaxBytes: höchste Größe
	// des Caches (Standard StandardMaxBytes).
	Verzeichnis string
	MaxBytes    int64
	Quelle      Quelle
	// Gesperrt meldet eine Wartung (nil: nie); dann antwortet der Dienst 503.
	Gesperrt func() bool
	Log      *slog.Logger
	Jetzt    func() time.Time

	// MaxGesamt und MaxJeKonto: gleichzeitige Regions-Antworten insgesamt und je
	// Konto (Standard 8 und 3, Konfiguration lod.max_gleichzeitig und lod.max_je_konto). BauFrist: Höchstdauer des Zusammensetzens einer
	// Regionsdatei; Antwortfrist: Höchstdauer einer Antwort; SchreibFrist:
	// Höchstdauer, die ein einzelner Schreibvorgang zum Client brauchen darf.
	MaxGesamt, MaxJeKonto int
	BauFrist              time.Duration
	AntwortFrist          time.Duration
	SchreibFrist          time.Duration
}

// Dienst liefert die Daten aus. Alle Methoden sind für nebenläufigen Gebrauch.
type Dienst struct {
	o     Optionen
	log   *slog.Logger
	cache *cache
	lim   *begrenzer

	// rm ordnet das Nachführen auf einen neuen Head (nur einer liest ihn).
	rm sync.Mutex
	// mu: die Stände je Welt (Schlüssel: Kennung der Gruppe oder "").
	mu      sync.RWMutex
	staende map[string]*stand

	// cm: Chunk-Zahlen je Regionshash (nur Köpfe, einmal gelesen).
	cm     sync.Mutex
	chunks map[string]int

	// epochenNr macht neue Epochen eindeutig.
	epochenNr atomic.Int64
}

// maxZwischenStaende: so viele übersprungene Generationen prüft der Dienst auf
// ein Zurückholen, bevor er eine neue Epoche annimmt.
const maxZwischenStaende = 256

// generationLeser ist der Teil des Speichers, der einzelne Generationen liest
// (*store.Store); ohne ihn nimmt der Dienst bei übersprungenen Generationen
// vorsichtshalber eine neue Epoche an.
type generationLeser interface {
	Generation(worldID string, n int64) (*api.Generation, error)
}

// stand ist der gehaltene Head einer Welt. Er wird nie verändert, nur ersetzt
// (bis auf die einmal gebaute Stand-Antwort, unter mu).
type stand struct {
	worldID  string
	nr       int64
	regionen map[karte.Region]api.FileEntry
	liste    []karte.Region // sortiert, nur gültige Koordinaten
	mc       string
	dataVer  int
	// epoche bleibt gleich, solange die Stände dieselbe Linie bilden (jeder
	// Stand baut auf dem vorigen auf, Zeitstempel der Chunks wachsen nur);
	// ein anderer Wert heißt: der Client darf nichts aus dem vorigen Stand
	// übernehmen (neue Welt, Zurückholen, Dienst neu gestartet).
	epoche string

	mu   sync.Mutex
	json []byte
	etag string
}

// Neu baut den Dienst und legt den Cache-Ordner an.
func Neu(o Optionen) (*Dienst, error) {
	if o.Verzeichnis == "" {
		return nil, errors.New("lod: Verzeichnis fehlt")
	}
	if o.Quelle == nil {
		return nil, errors.New("lod: Quelle fehlt")
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Jetzt == nil {
		o.Jetzt = time.Now
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = StandardMaxBytes
	}
	if o.MaxGesamt <= 0 {
		o.MaxGesamt = StandardMaxGesamt
	}
	if o.MaxJeKonto <= 0 {
		o.MaxJeKonto = StandardMaxJeKonto
	}
	if o.BauFrist <= 0 {
		o.BauFrist = standardBauFrist
	}
	if o.AntwortFrist <= 0 {
		o.AntwortFrist = standardAntwort
	}
	if o.SchreibFrist <= 0 {
		o.SchreibFrist = standardSchreibFrst
	}
	c, err := neuerCache(o.Verzeichnis, o.MaxBytes, o.Log, o.Jetzt)
	if err != nil {
		return nil, err
	}
	return &Dienst{o: o, log: o.Log, cache: c, lim: newBegrenzer(o.MaxGesamt, o.MaxJeKonto),
		staende: map[string]*stand{}, chunks: map[string]int{}}, nil
}

func (d *Dienst) gesperrt() bool { return d.o.Gesperrt != nil && d.o.Gesperrt() }

// Belegung meldet die Zahl der Regionsdateien im Cache und ihre Bytes.
func (d *Dienst) Belegung() (n int, bytes int64) { return d.cache.belegung() }

func fehler(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// etagPasst wertet If-None-Match aus (Liste, „*“, schwache Marken).
func etagPasst(header []string, etag string) bool {
	for _, h := range header {
		for _, part := range strings.Split(h, ",") {
			part = strings.TrimSpace(part)
			if part == "*" || strings.TrimPrefix(part, "W/") == etag {
				return true
			}
		}
	}
	return false
}

// ---- Stand nachführen ----

var errKeinStand = errors.New("es gibt noch keinen Stand")

// aktuell liefert den Stand der Welt (am Head), führt ihn bei einem neuen Head
// nach und verwirft dann überflüssige Cache-Einträge.
func (d *Dienst) aktuell(ctx context.Context, welt string) (*stand, error) {
	worldID, n := d.o.Quelle.HeadRefOf(welt)
	if worldID == "" || n < 1 {
		return nil, errKeinStand
	}
	d.mu.RLock()
	cur := d.staende[welt]
	d.mu.RUnlock()
	if cur != nil && cur.worldID == worldID && cur.nr == n {
		return cur, nil
	}

	d.rm.Lock()
	defer d.rm.Unlock()
	d.mu.RLock()
	cur = d.staende[welt]
	d.mu.RUnlock()
	if cur != nil && cur.worldID == worldID && cur.nr == n {
		return cur, nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	worldID, gen, err := d.o.Quelle.HeadGenOf(welt)
	if err != nil {
		return nil, fmt.Errorf("Head lesen: %w", err)
	}
	if gen == nil {
		return nil, errKeinStand
	}
	s := &stand{worldID: worldID, nr: gen.Number, regionen: map[karte.Region]api.FileEntry{}, mc: gen.MinecraftVersion,
		epoche: d.epocheFuer(cur, worldID, gen)}
	for r, f := range karte.Regionen(gen.Files) {
		if r.X < -maxRegionKoordinate || r.X > maxRegionKoordinate || r.Z < -maxRegionKoordinate || r.Z > maxRegionKoordinate {
			continue
		}
		s.regionen[r] = f
		s.liste = append(s.liste, r)
	}
	sortRegionen(s.liste)
	for _, f := range gen.Files {
		if f.Path == levelDatei {
			info, err := d.leseLevelDatei(ctx, f)
			if err != nil {
				d.log.Warn("LOD: level.dat nicht gelesen, data_version bleibt leer", "err", err)
			}
			s.dataVer = info.dataVersion
			if s.mc == "" {
				s.mc = info.mcVersion
			}
			break
		}
	}

	d.mu.Lock()
	d.staende[welt] = s
	keep := map[string]bool{}
	for _, st := range d.staende {
		for _, f := range st.regionen {
			keep[f.SHA256] = true
		}
	}
	d.mu.Unlock()
	if v := d.cache.behalte(keep); v > 0 {
		d.log.Info("LOD: Cache-Einträge früherer Stände verworfen", "anzahl", v)
	}
	d.cm.Lock()
	for k := range d.chunks {
		if !keep[k] {
			delete(d.chunks, k)
		}
	}
	d.cm.Unlock()
	d.log.Info("LOD: Stand übernommen", "welt", welt, "generation", s.nr, "regionen", len(s.liste),
		"mc_version", s.mc, "data_version", s.dataVer)
	return s, nil
}

func (d *Dienst) neueEpoche() string {
	return strconv.FormatInt(d.o.Jetzt().UnixNano(), 36) + "-" + strconv.FormatInt(d.epochenNr.Add(1), 36)
}

// epocheFuer bestimmt die Epoche des neuen Stands gen (prev: der bisherige
// Stand der Welt, nil beim ersten). Die Epoche bleibt, wenn gen auf prev
// aufbaut: dieselbe Weltkennung, eine höhere Nummer, und weder gen noch eine
// dazwischen liegende Generation hat einen Stand zurückgeholt (RestoredFrom).
// Sonst – neue Welt, Zurückholen, Rückfall der Nummer, erster Stand nach dem
// Start, nicht prüfbare Lücke – gilt eine neue Epoche. Der Client wirft dann
// seinen Merkstand weg (since und tag gelten nur innerhalb einer Epoche).
func (d *Dienst) epocheFuer(prev *stand, worldID string, gen *api.Generation) string {
	if prev == nil || prev.worldID != worldID || gen.Number <= prev.nr || gen.RestoredFrom != nil {
		return d.neueEpoche()
	}
	if gen.Number-prev.nr > 1 {
		gl, ok := d.o.Quelle.(generationLeser)
		if !ok || gen.Number-prev.nr > maxZwischenStaende {
			return d.neueEpoche()
		}
		for n := prev.nr + 1; n < gen.Number; n++ {
			g, err := gl.Generation(worldID, n)
			if err != nil || g.RestoredFrom != nil {
				return d.neueEpoche()
			}
		}
	}
	return prev.epoche
}

func sortRegionen(rs []karte.Region) {
	slices.SortFunc(rs, func(a, b karte.Region) int {
		if a.X != b.X {
			return a.X - b.X
		}
		return a.Z - b.Z
	})
}

// grenzBuffer nimmt höchstens max Bytes an.
type grenzBuffer struct {
	bytes.Buffer
	max int
}

func (g *grenzBuffer) Write(p []byte) (int, error) {
	if g.Len()+len(p) > g.max {
		return 0, errors.New("zu groß")
	}
	return g.Buffer.Write(p)
}

// leseLevelDatei setzt level.dat zusammen (klein) und liest die Versionen.
func (d *Dienst) leseLevelDatei(ctx context.Context, f api.FileEntry) (levelInfo, error) {
	if f.Size > maxLevelDatei {
		return levelInfo{}, fmt.Errorf("level.dat hat %d Bytes", f.Size)
	}
	buf := &grenzBuffer{max: maxLevelDatei}
	if err := karte.Zusammensetzen(ctx, d.o.Quelle, f, buf); err != nil {
		return levelInfo{}, err
	}
	return leseLevel(&buf.Buffer)
}

// ---- Kopf aus den Blobs (ohne die Datei zusammenzusetzen) ----

// kopfAusBlobs liest die ersten 8192 Byte der Regionsdatei f direkt aus ihren
// Blobs (der Kopf ist das erste Segment des Rezepts; auch kleinere Segmente
// werden aneinandergesetzt).
func (d *Dienst) kopfAusBlobs(f api.FileEntry) ([]byte, error) {
	var segs []api.Segment
	if f.Recipe == "" {
		segs = []api.Segment{{SHA256: f.SHA256, Size: f.Size}}
	} else {
		rc, _, err := d.o.Quelle.OpenBlob(f.Recipe)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(rc, api.MaxRecipeSize+1))
		rc.Close()
		if err != nil {
			return nil, err
		}
		if segs, err = api.ParseRecipe(data); err != nil {
			return nil, err
		}
	}
	out := make([]byte, 0, kopfBytes)
	for _, s := range segs {
		if len(out) >= kopfBytes {
			break
		}
		rc, size, err := d.o.Quelle.OpenBlob(s.SHA256)
		if err != nil {
			return nil, err
		}
		want := min(int64(kopfBytes-len(out)), size)
		buf := make([]byte, want)
		_, err = io.ReadFull(rc, buf)
		rc.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, buf...)
	}
	if len(out) < kopfBytes {
		return nil, ErrKopfKaputt
	}
	return out, nil
}

// chunkZahl liefert die Zahl der belegten Plätze der Region f (gemerkt je Hash).
func (d *Dienst) chunkZahl(f api.FileEntry) (int, error) {
	d.cm.Lock()
	n, ok := d.chunks[f.SHA256]
	d.cm.Unlock()
	if ok {
		return n, nil
	}
	head, err := d.kopfAusBlobs(f)
	if err != nil {
		return 0, err
	}
	k, err := parseKopf(head)
	if err != nil {
		return 0, err
	}
	n = k.zaehleChunks()
	d.cm.Lock()
	d.chunks[f.SHA256] = n
	d.cm.Unlock()
	return n, nil
}

// ---- GET /v1/lod/stand ----

type regionJSON struct {
	X      int    `json:"x"`
	Z      int    `json:"z"`
	Tag    string `json:"tag"`
	Chunks int    `json:"chunks"`
}

type standJSON struct {
	Generation int64 `json:"generation"`
	// Epoche: siehe stand.epoche. Der Client verwirft seinen Merkstand (tag,
	// since), sobald sie sich ändert. Generation ist nur ein Zähler innerhalb
	// der Epoche und steigt mit jedem Zwischenstand.
	Epoche      string       `json:"epoche"`
	MCVersion   string       `json:"mc_version"`
	DataVersion int          `json:"data_version"`
	Regionen    []regionJSON `json:"regionen"`
}

// standAntwort baut (einmal je Stand) die JSON-Antwort. Regionen, deren Kopf
// nicht lesbar ist, fehlen darin (der Client fragt sie nicht an) und stehen im Log.
func (d *Dienst) standAntwort(s *stand) ([]byte, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.json != nil {
		return s.json, s.etag
	}
	out := standJSON{Generation: s.nr, Epoche: s.epoche, MCVersion: s.mc, DataVersion: s.dataVer, Regionen: make([]regionJSON, 0, len(s.liste))}
	kaputt := 0
	for _, r := range s.liste {
		f := s.regionen[r]
		n, err := d.chunkZahl(f)
		if err != nil {
			kaputt++
			d.log.Warn("LOD: Region im Stand nicht lesbar, sie fehlt in der Liste", "region", r.Name(), "err", err)
			continue
		}
		out.Regionen = append(out.Regionen, regionJSON{X: r.X, Z: r.Z, Tag: f.SHA256, Chunks: n})
	}
	b, _ := json.Marshal(out)
	sum := sha256.Sum256(b)
	s.json, s.etag = b, `"`+hex.EncodeToString(sum[:8])+`"`
	return s.json, s.etag
}

// Stand antwortet auf GET /v1/lod/stand. welt: Kennung der Welt der Gruppe
// (vom Aufrufer geprüft; "": die erste).
func (d *Dienst) Stand(w http.ResponseWriter, r *http.Request, welt string) {
	if d.gesperrt() {
		w.Header().Set("Retry-After", "60")
		fehler(w, http.StatusServiceUnavailable, "Wartung – bitte später noch einmal")
		return
	}
	s, err := d.aktuell(r.Context(), welt)
	if err != nil {
		d.standFehler(w, err)
		return
	}
	body, etag := d.standAntwort(s)
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("X-Lod-Generation", strconv.FormatInt(s.nr, 10))
	h.Set("Cache-Control", "private, no-cache")
	if etagPasst(r.Header.Values("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", "application/json")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method == http.MethodHead {
		return
	}
	w.Write(body)
}

func (d *Dienst) standFehler(w http.ResponseWriter, err error) {
	if errors.Is(err, errKeinStand) {
		fehler(w, http.StatusNotFound, "es gibt noch keinen Stand")
		return
	}
	d.log.Error("LOD: Stand nicht lesbar", "err", err)
	fehler(w, http.StatusInternalServerError, "der Stand ist gerade nicht lesbar")
}

// ---- GET /v1/lod/region/{x}/{z} ----

// parseSince liest since: nur Ziffern, höchstens maxSinceZiffern; fehlt es, ist
// es -1 (alle Chunks).
func parseSince(vals []string) (int64, bool, bool) {
	switch len(vals) {
	case 0:
		return -1, false, true
	case 1:
	default:
		return 0, false, false
	}
	s := vals[0]
	if s == "" || len(s) > maxSinceZiffern {
		return 0, false, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false, false
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, true, err == nil
}

// Region antwortet auf GET /v1/lod/region/{x}/{z}?since=…: ein Binärstrom aus
// Datensätzen (Big Endian)
//
//	int32 chunkX, int32 chunkZ, int32 zeitstempel, int32 laenge,
//	uint8 kompression, byte[laenge-1] daten
//
// für alle belegten Chunks der Region mit Zeitstempel > since (ohne since: alle),
// nach Dateiposition. xs und zs sind die Rohwerte der Anfrage; sie werden
// streng als Zahlen gelesen. konto begrenzt die gleichzeitigen Antworten je
// Konto; der Aufrufer hat die Mitgliedschaft schon geprüft.
func (d *Dienst) Region(w http.ResponseWriter, r *http.Request, welt, xs, zs, konto string) {
	start := time.Now()
	x, ok1 := karte.ParseKoordinate(xs)
	z, ok2 := karte.ParseKoordinate(zs)
	if !ok1 || !ok2 {
		fehler(w, http.StatusBadRequest, "ungültige Regionskoordinaten")
		return
	}
	since, hasSince, ok := parseSince(r.URL.Query()["since"])
	if !ok {
		fehler(w, http.StatusBadRequest, "ungültiger Wert für since (erwartet: Unix-Sekunden, nur Ziffern)")
		return
	}
	if d.gesperrt() {
		w.Header().Set("Retry-After", "60")
		fehler(w, http.StatusServiceUnavailable, "Wartung – bitte später noch einmal")
		return
	}
	s, err := d.aktuell(r.Context(), welt)
	if err != nil {
		d.standFehler(w, err)
		return
	}
	reg := karte.Region{X: x, Z: z}
	f, found := s.regionen[reg]
	if !found {
		fehler(w, http.StatusNotFound, "diese Region gibt es im Stand nicht")
		return
	}

	etag := `"` + f.SHA256 + `"`
	if hasSince {
		etag = `"` + f.SHA256 + "-" + strconv.FormatInt(since, 10) + `"`
	}
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("X-Lod-Generation", strconv.FormatInt(s.nr, 10))
	h.Set("Cache-Control", "private, no-cache")
	if etagPasst(r.Header.Values("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	frei, ok := d.lim.nimm(konto)
	if !ok {
		h.Del("ETag")
		h.Set("Retry-After", "2")
		fehler(w, http.StatusTooManyRequests, "zu viele gleichzeitige LOD-Anfragen – bitte einen Moment warten")
		return
	}
	defer frei()

	ctx, cancel := context.WithTimeout(r.Context(), d.o.AntwortFrist)
	defer cancel()
	t, err := d.cache.hole(ctx, f.SHA256, d.o.BauFrist, func(ctx context.Context, w io.Writer) error {
		return karte.Zusammensetzen(ctx, d.o.Quelle, f, w)
	})
	if err != nil {
		d.regionFehler(w, h, reg, err)
		return
	}
	defer t.Close()

	k, err := leseKopf(t.f, t.size)
	if err != nil {
		d.log.Error("LOD: Regionsdatei kaputt", "region", reg.Name(), "err", err)
		h.Del("ETag")
		fehler(w, http.StatusBadGateway, "die Region ist im Speicher des Koordinators beschädigt")
		return
	}
	refs, verworfen := k.auswahl(t.size, since)
	sets := make([]satz, 0, len(refs))
	extern := 0
	var gesamt int64
	for _, c := range refs {
		s, ok, ext, err := pruefeSatz(t.f, t.size, c)
		switch {
		case err != nil:
			d.log.Error("LOD: Regionsdatei nicht lesbar", "region", reg.Name(), "err", err)
			h.Del("ETag")
			fehler(w, http.StatusInternalServerError, "die Region konnte nicht gelesen werden")
			return
		case ext:
			extern++
		case !ok:
			verworfen++
		default:
			sets = append(sets, s)
			gesamt += s.bytes()
		}
	}

	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.FormatInt(gesamt, 10))
	h.Set("X-Lod-Chunks", strconv.Itoa(len(sets)))
	if r.Method == http.MethodHead {
		return
	}
	gesendet, serr := d.sende(ctx, w, t.f, reg, sets)
	cache := "treffer"
	if t.gebaut {
		cache = "gebaut"
	}
	args := []any{"region", reg.Name(), "chunks", len(sets), "bytes", gesendet, "dauer", time.Since(start).Round(time.Millisecond), "cache", cache}
	if hasSince {
		args = append(args, "since", since)
	}
	if verworfen+extern > 0 {
		args = append(args, "übersprungen", verworfen, "extern", extern)
	}
	if serr != nil {
		// Die Antwort ist kürzer als angekündigt: net/http schließt die
		// Verbindung, der Client sieht den Abbruch.
		d.log.Warn("LOD: Region abgebrochen", append(args, "err", serr)...)
		return
	}
	d.log.Info("LOD: Region ausgeliefert", args...)
}

func (d *Dienst) regionFehler(w http.ResponseWriter, h http.Header, reg karte.Region, err error) {
	h.Del("ETag")
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		d.log.Warn("LOD: Zeitlimit beim Bereitstellen der Region", "region", reg.Name())
		fehler(w, http.StatusGatewayTimeout, "die Region war nicht rechtzeitig bereit")
	case errors.Is(err, context.Canceled):
		fehler(w, http.StatusServiceUnavailable, "abgebrochen")
	case errors.Is(err, karte.ErrRegionKaputt):
		d.log.Error("LOD: Region nicht aus dem Speicher zusammensetzbar", "region", reg.Name(), "err", err)
		fehler(w, http.StatusBadGateway, "die Region ist im Speicher des Koordinators unvollständig oder beschädigt")
	default:
		d.log.Error("LOD: Region nicht bereitgestellt", "region", reg.Name(), "err", err)
		fehler(w, http.StatusInternalServerError, "die Region konnte nicht bereitgestellt werden")
	}
}

// fristWriter setzt vor jedem Schreiben eine Frist (damit ein Client, der nichts
// mehr abnimmt, den Platz nicht ewig hält).
type fristWriter struct {
	w  io.Writer
	rc *http.ResponseController
	d  time.Duration
}

func (f fristWriter) Write(p []byte) (int, error) {
	_ = f.rc.SetWriteDeadline(time.Now().Add(f.d)) // nicht jeder Writer kann es (Tests)
	return f.w.Write(p)
}

// sende schreibt die Datensätze; es liest je Datensatz nur dessen Daten.
func (d *Dienst) sende(ctx context.Context, w http.ResponseWriter, f io.ReaderAt, reg karte.Region, sets []satz) (int64, error) {
	bw := bufio.NewWriterSize(fristWriter{w: w, rc: http.NewResponseController(w), d: d.o.SchreibFrist}, 64<<10)
	var buf []byte
	var sent int64
	var hdr [satzKopf]byte
	for _, s := range sets {
		if err := ctx.Err(); err != nil {
			return sent, err
		}
		n := int(s.laenge) - 1
		if cap(buf) < n {
			buf = make([]byte, n)
		}
		buf = buf[:n]
		if _, err := f.ReadAt(buf, s.offset+5); err != nil {
			return sent, fmt.Errorf("Datensatz %d: %w", s.index, err)
		}
		binary.BigEndian.PutUint32(hdr[0:], uint32(int32(reg.X*32+s.index%32)))
		binary.BigEndian.PutUint32(hdr[4:], uint32(int32(reg.Z*32+s.index/32)))
		binary.BigEndian.PutUint32(hdr[8:], s.zeit)
		binary.BigEndian.PutUint32(hdr[12:], s.laenge)
		hdr[16] = s.komp
		if _, err := bw.Write(hdr[:]); err != nil {
			return sent, err
		}
		if _, err := bw.Write(buf); err != nil {
			return sent, err
		}
		sent += s.bytes()
	}
	return sent, bw.Flush()
}
