package lod

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/store"
)

// ---- Bausteine: .mca, level.dat, Speicher ----

// tc ist ein Chunk einer synthetischen Region.
type tc struct {
	slot int // x + 32*z
	ts   uint32
	comp byte
	data []byte
}

// mca baut eine Regionsdatei im echten Layout: 1024 Ortseinträge, 1024
// Zeitstempel, Datensätze ab Sektor 2 (Länge, Kompressionsbyte, Daten), auf
// ganze Sektoren aufgefüllt.
func mca(chunks ...tc) []byte {
	head := make([]byte, kopfBytes)
	var body []byte
	cursor := 2
	for _, c := range chunks {
		rec := make([]byte, 5+len(c.data))
		binary.BigEndian.PutUint32(rec, uint32(1+len(c.data)))
		rec[4] = c.comp
		copy(rec[5:], c.data)
		n := (len(rec) + sektor - 1) / sektor
		binary.BigEndian.PutUint32(head[4*c.slot:], uint32(cursor<<8|n))
		binary.BigEndian.PutUint32(head[sektor+4*c.slot:], c.ts)
		body = append(body, rec...)
		body = append(body, make([]byte, n*sektor-len(rec))...)
		cursor += n
	}
	return append(head, body...)
}

func nbtName(typ byte, name string) []byte {
	b := []byte{typ, byte(len(name) >> 8), byte(len(name))}
	return append(b, name...)
}

// levelDat baut ein level.dat mit Data.DataVersion und Data.Version.Name (und
// etwas Ballast davor, den der Leser überspringen muss).
func levelDat(dataVersion int32, mc string) []byte {
	var b bytes.Buffer
	b.Write(nbtName(nbtCompound, ""))
	b.Write(nbtName(nbtCompound, "Data"))
	b.Write(nbtName(nbtList, "Ballast"))
	b.WriteByte(nbtString)
	b.Write([]byte{0, 0, 0, 2})
	for _, s := range []string{"ab", "cde"} {
		b.Write([]byte{0, byte(len(s))})
		b.WriteString(s)
	}
	b.Write(nbtName(nbtLongArray, "Lang"))
	b.Write([]byte{0, 0, 0, 1, 1, 2, 3, 4, 5, 6, 7, 8})
	b.Write(nbtName(nbtInt, "DataVersion"))
	binary.Write(&b, binary.BigEndian, dataVersion)
	b.Write(nbtName(nbtCompound, "Version"))
	b.Write(nbtName(nbtString, "Name"))
	b.Write([]byte{0, byte(len(mc))})
	b.WriteString(mc)
	b.WriteByte(nbtEnd) // Version
	b.WriteByte(nbtEnd) // Data
	b.WriteByte(nbtEnd) // Wurzel
	var z bytes.Buffer
	zw := gzip.NewWriter(&z)
	zw.Write(b.Bytes())
	zw.Close()
	return z.Bytes()
}

// quelle ist ein Speicher im Arbeitsspeicher; opens zählt die geöffneten Blobs,
// gate (wenn gesetzt) hält OpenBlob des Blobs gate an, bis der Kanal zu ist.
type quelle struct {
	mu    sync.Mutex
	blobs map[string][]byte
	gen   *api.Generation
	world string
	opens map[string]int
	gate  map[string]chan struct{}
}

func newQuelle() *quelle {
	return &quelle{blobs: map[string][]byte{}, opens: map[string]int{}, gate: map[string]chan struct{}{}, world: "sw1"}
}

type nopCloser struct{ *bytes.Reader }

func (nopCloser) Close() error { return nil }

func (q *quelle) OpenBlob(sha string) (io.ReadSeekCloser, int64, error) {
	q.mu.Lock()
	g := q.gate[sha]
	b, ok := q.blobs[sha]
	q.opens[sha]++
	q.mu.Unlock()
	if g != nil {
		<-g
	}
	if !ok {
		return nil, 0, fmt.Errorf("%w: Blob %s", store.ErrNotFound, sha)
	}
	return nopCloser{bytes.NewReader(b)}, int64(len(b)), nil
}

func (q *quelle) HeadRefOf(string) (string, int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.gen == nil {
		return "", 0
	}
	return q.world, q.gen.Number
}

func (q *quelle) HeadGenOf(string) (string, *api.Generation, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.gen == nil {
		return "", nil, nil
	}
	g := *q.gen
	g.Files = append([]api.FileEntry(nil), q.gen.Files...)
	return q.world, &g, nil
}

func (q *quelle) put(data []byte) string {
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	q.mu.Lock()
	q.blobs[sha] = data
	q.mu.Unlock()
	return sha
}

// datei legt data ab: segmentiert (Kopf | Rest, mit Rezept) oder als ein Blob.
func (q *quelle) datei(path string, data []byte, segmentiert bool) api.FileEntry {
	sum := sha256.Sum256(data)
	f := api.FileEntry{Path: path, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	if !segmentiert {
		q.put(data)
		return f
	}
	segs := []api.Segment{{SHA256: q.put(data[:kopfBytes]), Size: kopfBytes}}
	if len(data) > kopfBytes {
		segs = append(segs, api.Segment{SHA256: q.put(data[kopfBytes:]), Size: int64(len(data) - kopfBytes)})
	}
	r, err := api.EncodeRecipe(segs)
	if err != nil {
		panic(err)
	}
	f.Recipe = q.put(r)
	return f
}

func (q *quelle) setze(nr int64, mcVersion string, files ...api.FileEntry) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.gen = &api.Generation{Number: nr, WorldID: q.world, MinecraftVersion: mcVersion, Files: files}
}

func (q *quelle) oeffnungen() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := 0
	for _, c := range q.opens {
		n += c
	}
	return n
}

const regPfad = "dimensions/minecraft/overworld/region/"

func regName(x, z int) string { return fmt.Sprintf("%sr.%d.%d.mca", regPfad, x, z) }

// ---- Testumgebung ----

type env struct {
	t   *testing.T
	q   *quelle
	d   *Dienst
	dir string
	log *bytes.Buffer
	now *time.Time
	mu  sync.Mutex
}

func newEnv(t *testing.T, tweak func(*Optionen)) *env {
	t.Helper()
	e := &env{t: t, q: newQuelle(), dir: filepath.Join(t.TempDir(), "cache"), log: &bytes.Buffer{}}
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	e.now = &start
	o := Optionen{Verzeichnis: e.dir, Quelle: e.q, Log: slog.New(slog.NewTextHandler(&lockedWriter{mu: &e.mu, w: e.log}, nil)),
		Jetzt: func() time.Time { e.mu.Lock(); defer e.mu.Unlock(); *e.now = e.now.Add(time.Second); return *e.now }}
	if tweak != nil {
		tweak(&o)
	}
	d, err := Neu(o)
	if err != nil {
		t.Fatal(err)
	}
	e.d = d
	return e
}

type lockedWriter struct {
	mu *sync.Mutex
	w  *bytes.Buffer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (e *env) logText() string { e.mu.Lock(); defer e.mu.Unlock(); return e.log.String() }

func (e *env) region(konto string, x, z, query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	url := "/v1/lod/region/" + x + "/" + z
	if query != "" {
		url += "?" + query
	}
	req := httptest.NewRequest(http.MethodGet, url, nil)
	e.d.Region(rec, req, "", x, z, konto)
	return rec
}

func (e *env) stand() (*httptest.ResponseRecorder, standJSON) {
	rec := httptest.NewRecorder()
	e.d.Stand(rec, httptest.NewRequest(http.MethodGet, "/v1/lod/stand", nil), "")
	var s standJSON
	if rec.Code == 200 {
		if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
			e.t.Fatalf("Stand-JSON: %v: %s", err, rec.Body.String())
		}
	}
	return rec, s
}

func (e *env) cacheDateien() []string {
	ents, _ := os.ReadDir(e.dir)
	var out []string
	for _, f := range ents {
		out = append(out, f.Name())
	}
	return out
}

type rec struct {
	x, z   int32
	ts     uint32
	laenge uint32
	komp   byte
	daten  []byte
}

// parseStrom liest den Binärstrom des Vertrags.
func parseStrom(t *testing.T, b []byte) []rec {
	t.Helper()
	var out []rec
	for len(b) > 0 {
		if len(b) < satzKopf {
			t.Fatalf("Strom endet im Kopf eines Datensatzes (%d Bytes übrig)", len(b))
		}
		r := rec{x: int32(binary.BigEndian.Uint32(b)), z: int32(binary.BigEndian.Uint32(b[4:])),
			ts: binary.BigEndian.Uint32(b[8:]), laenge: binary.BigEndian.Uint32(b[12:]), komp: b[16]}
		n := int(r.laenge) - 1
		if len(b) < satzKopf+n {
			t.Fatalf("Strom endet in den Daten (Länge %d)", r.laenge)
		}
		r.daten = b[satzKopf : satzKopf+n]
		out = append(out, r)
		b = b[satzKopf+n:]
	}
	return out
}

func patterned(n int, seed byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = seed + byte(i*7)
	}
	return b
}

// standardRegion legt die Region (1,-1) mit drei Chunks ab: Platz 0 (ts 100),
// Platz 70 = x6/z2 (ts 200, über einen Sektor groß) und Platz 1023 (ts 300).
func (e *env) standardRegion(segmentiert bool) (api.FileEntry, []tc) {
	chunks := []tc{
		{slot: 0, ts: 100, comp: 2, data: patterned(300, 1)},
		{slot: 70, ts: 200, comp: 2, data: patterned(6000, 2)},
		{slot: 1023, ts: 300, comp: 4, data: patterned(10, 3)},
	}
	f := e.q.datei(regName(1, -1), mca(chunks...), segmentiert)
	e.q.setze(5, "26.2", f)
	return f, chunks
}

// ---- Tests ----

func TestRegionZusammensetzenUndLesen(t *testing.T) {
	for _, segmentiert := range []bool{true, false} {
		t.Run(fmt.Sprintf("segmentiert=%v", segmentiert), func(t *testing.T) {
			e := newEnv(t, nil)
			f, chunks := e.standardRegion(segmentiert)
			r := e.region("a", "1", "-1", "")
			if r.Code != 200 {
				t.Fatalf("Status %d: %s", r.Code, r.Body)
			}
			recs := parseStrom(t, r.Body.Bytes())
			if len(recs) != 3 {
				t.Fatalf("%d Datensätze, erwartet 3", len(recs))
			}
			want := []struct {
				x, z int32
				c    tc
			}{{32, -32, chunks[0]}, {38, -30, chunks[1]}, {63, -1, chunks[2]}}
			for i, w := range want {
				g := recs[i]
				if g.x != w.x || g.z != w.z || g.ts != w.c.ts || g.komp != w.c.comp || !bytes.Equal(g.daten, w.c.data) || g.laenge != uint32(1+len(w.c.data)) {
					t.Errorf("Datensatz %d: x%d z%d ts%d komp%d länge%d, erwartet %+v", i, g.x, g.z, g.ts, g.komp, g.laenge, w)
				}
			}
			if cl := r.Header().Get("Content-Length"); cl != strconv.Itoa(r.Body.Len()) {
				t.Errorf("Content-Length %s, Körper %d", cl, r.Body.Len())
			}
			if r.Header().Get("ETag") != `"`+f.SHA256+`"` || r.Header().Get("X-Lod-Generation") != "5" || r.Header().Get("X-Lod-Chunks") != "3" {
				t.Errorf("Köpfe: %v", r.Header())
			}
			if _, err := os.Stat(filepath.Join(e.dir, f.SHA256+".mca")); err != nil {
				t.Errorf("Regionsdatei nicht im Cache: %v", err)
			}
			// Zweite Antwort kommt aus dem Cache: kein Blob wird mehr geöffnet.
			before := e.q.oeffnungen()
			if r2 := e.region("a", "1", "-1", ""); r2.Code != 200 || !bytes.Equal(r2.Body.Bytes(), r.Body.Bytes()) {
				t.Fatalf("zweite Antwort: %d", r2.Code)
			}
			if e.q.oeffnungen() != before {
				t.Errorf("Cache-Treffer öffnet Blobs")
			}
			log := e.logText()
			for _, s := range []string{"LOD: Region ausgeliefert", "region=r.1.-1.mca", "chunks=3", "bytes=" + strconv.Itoa(r.Body.Len()), "cache=gebaut", "cache=treffer"} {
				if !strings.Contains(log, s) {
					t.Errorf("Logzeile fehlt %q:\n%s", s, log)
				}
			}
		})
	}
}

func TestRegionSinceFilter(t *testing.T) {
	e := newEnv(t, nil)
	e.standardRegion(true)
	for _, c := range []struct {
		query string
		want  []int32 // x der gelieferten Chunks
	}{
		{"since=0", []int32{32, 38, 63}},
		{"since=99", []int32{32, 38, 63}},
		{"since=100", []int32{38, 63}}, // streng größer
		{"since=299", []int32{63}},
		{"since=300", nil},
		{"since=99999999999", nil},
	} {
		r := e.region("a", "1", "-1", c.query)
		if r.Code != 200 {
			t.Fatalf("%s: %d", c.query, r.Code)
		}
		var got []int32
		for _, x := range parseStrom(t, r.Body.Bytes()) {
			got = append(got, x.x)
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: %v, erwartet %v", c.query, got, c.want)
		}
		if r.Header().Get("Content-Length") != strconv.Itoa(r.Body.Len()) {
			t.Errorf("%s: Content-Length", c.query)
		}
	}
	// Verschiedene since → verschiedene ETags; gleiche Marke → 304 ohne Körper.
	r1 := e.region("a", "1", "-1", "since=100")
	etag := r1.Header().Get("ETag")
	if etag == "" || etag == e.region("a", "1", "-1", "since=200").Header().Get("ETag") {
		t.Errorf("ETag je since nicht verschieden: %q", etag)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/lod/region/1/-1?since=100", nil)
	req.Header.Set("If-None-Match", etag)
	e.d.Region(rec, req, "", "1", "-1", "a")
	if rec.Code != 304 || rec.Body.Len() != 0 {
		t.Errorf("If-None-Match: %d, %d Bytes", rec.Code, rec.Body.Len())
	}
}

func TestRegionLeereRegion(t *testing.T) {
	e := newEnv(t, nil)
	f := e.q.datei(regName(0, 0), mca(), true) // Kopf ohne Chunks
	e.q.setze(1, "26.2", f)
	r := e.region("a", "0", "0", "")
	if r.Code != 200 || r.Body.Len() != 0 || r.Header().Get("Content-Length") != "0" {
		t.Fatalf("leere Region: %d, %d Bytes, CL %q", r.Code, r.Body.Len(), r.Header().Get("Content-Length"))
	}
	if _, s := e.stand(); len(s.Regionen) != 1 || s.Regionen[0].Chunks != 0 {
		t.Errorf("Stand der leeren Region: %+v", s.Regionen)
	}
}

func TestRegionKaputtes(t *testing.T) {
	good := tc{slot: 5, ts: 50, comp: 2, data: patterned(100, 9)}

	t.Run("zu kurzer Kopf", func(t *testing.T) {
		e := newEnv(t, nil)
		f := e.q.datei(regName(0, 0), []byte("klein"), false)
		g := e.q.datei(regName(1, 0), mca(good), true)
		e.q.setze(1, "26.2", f, g)
		r := e.region("a", "0", "0", "")
		if r.Code != http.StatusBadGateway || !strings.Contains(r.Body.String(), "error") {
			t.Fatalf("kurze Datei: %d %s", r.Code, r.Body)
		}
		// Die gute Region daneben geht, der Stand lässt die kaputte weg.
		if r := e.region("a", "1", "0", ""); r.Code != 200 {
			t.Fatalf("gute Region: %d", r.Code)
		}
		if _, s := e.stand(); len(s.Regionen) != 1 || s.Regionen[0].X != 1 {
			t.Errorf("Stand: %+v", s.Regionen)
		}
	})

	t.Run("Blob fehlt", func(t *testing.T) {
		e := newEnv(t, nil)
		f := e.q.datei(regName(0, 0), mca(good), true)
		e.q.mu.Lock()
		for sha := range e.q.blobs { // alle Segmente weg (das Rezept bleibt)
			if sha != f.Recipe {
				delete(e.q.blobs, sha)
			}
		}
		e.q.mu.Unlock()
		e.q.setze(1, "26.2", f)
		if r := e.region("a", "0", "0", ""); r.Code != http.StatusBadGateway {
			t.Fatalf("fehlender Blob: %d %s", r.Code, r.Body)
		}
		if n := len(e.cacheDateien()); n != 0 {
			t.Errorf("Reste im Cache: %v", e.cacheDateien())
		}
	})

	t.Run("falscher Hash", func(t *testing.T) {
		e := newEnv(t, nil)
		f := e.q.datei(regName(0, 0), mca(good), false)
		f.SHA256 = strings.Repeat("ab", 32) // Datei passt nicht zum Eintrag
		e.q.setze(1, "26.2", f)
		if r := e.region("a", "0", "0", ""); r.Code != http.StatusBadGateway {
			t.Fatalf("falscher Hash: %d", r.Code)
		}
		if n := len(e.cacheDateien()); n != 0 {
			t.Errorf("Reste im Cache: %v", e.cacheDateien())
		}
	})

	t.Run("kaputte Datensätze werden ausgelassen", func(t *testing.T) {
		data := mca(good,
			tc{slot: 6, ts: 60, comp: 2, data: patterned(50, 4)},
			tc{slot: 7, ts: 70, comp: 2 | 0x80, data: nil},      // extern gelagert
			tc{slot: 8, ts: 80, comp: 0, data: patterned(5, 1)}, // Kompression 0
			tc{slot: 9, ts: 90, comp: 2, data: patterned(5, 1)},
			tc{slot: 12, ts: 120, comp: 2, data: patterned(77, 5)}, // dahinter noch Platz: nur die Längenprüfung hält Platz 9 auf
		)
		// Platz 10: Eintrag zeigt hinter das Dateiende; Platz 11: Offset im Kopf.
		binary.BigEndian.PutUint32(data[4*10:], uint32(9999<<8|1))
		binary.BigEndian.PutUint32(data[sektor+4*10:], 100)
		binary.BigEndian.PutUint32(data[4*11:], uint32(1<<8|1))
		binary.BigEndian.PutUint32(data[sektor+4*11:], 110)
		// Platz 9: Länge größer als seine Sektoren.
		off9 := int(binary.BigEndian.Uint32(data[4*9:])>>8) * sektor
		binary.BigEndian.PutUint32(data[off9:], 5000)
		// Platz 6: Länge 0.
		off6 := int(binary.BigEndian.Uint32(data[4*6:])>>8) * sektor
		binary.BigEndian.PutUint32(data[off6:], 0)

		e := newEnv(t, nil)
		f := e.q.datei(regName(0, 0), data, true)
		e.q.setze(1, "26.2", f)
		r := e.region("a", "0", "0", "")
		if r.Code != 200 {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
		recs := parseStrom(t, r.Body.Bytes())
		if len(recs) != 2 || recs[0].x != 5 || !bytes.Equal(recs[0].daten, good.data) || recs[1].x != 12 {
			t.Fatalf("Datensätze: %+v", recs)
		}
		if !strings.Contains(e.logText(), "extern=1") || !strings.Contains(e.logText(), "übersprungen=") {
			t.Errorf("Auslassungen nicht im Log:\n%s", e.logText())
		}
	})

	t.Run("abgeschnittene Datei", func(t *testing.T) {
		data := mca(good, tc{slot: 6, ts: 60, comp: 2, data: patterned(5000, 4)})
		data = data[:len(data)-4096] // letzter Chunk ohne seinen zweiten Sektor
		e := newEnv(t, nil)
		f := e.q.datei(regName(0, 0), data, false)
		e.q.setze(1, "26.2", f)
		r := e.region("a", "0", "0", "")
		recs := parseStrom(t, r.Body.Bytes())
		if r.Code != 200 || len(recs) != 1 || recs[0].x != 5 {
			t.Fatalf("%d, %+v", r.Code, recs)
		}
	})
}

func TestRegionEingaben(t *testing.T) {
	e := newEnv(t, nil)
	e.standardRegion(true)
	for _, c := range []struct {
		x, z, q string
		code    int
	}{
		{"01", "-1", "", 400},
		{"1", "-0", "", 400},
		{"1", "abc", "", 400},
		{"..", "-1", "", 400},
		{"1%2f..", "-1", "", 400},
		{"+1", "-1", "", 400},
		{"1234567890", "-1", "", 400},
		{"1", "-1", "since=-1", 400},
		{"1", "-1", "since=1.5", 400},
		{"1", "-1", "since=abc", 400},
		{"1", "-1", "since=", 400},
		{"1", "-1", "since=1&since=2", 400},
		{"1", "-1", "since=1234567890123", 400},
		{"1", "1", "", 404},
		{"0", "0", "", 404},
		{"1", "-1", "since=5", 200},
	} {
		if r := e.region("a", c.x, c.z, c.q); r.Code != c.code {
			t.Errorf("x=%q z=%q ?%s: %d, erwartet %d (%s)", c.x, c.z, c.q, r.Code, c.code, r.Body)
		}
	}
	for _, n := range e.cacheDateien() {
		if !strings.HasSuffix(n, ".mca") || len(n) != 68 {
			t.Errorf("unerwartete Datei im Cache: %s", n)
		}
	}
}

func TestStandInhalt(t *testing.T) {
	e := newEnv(t, nil)
	if r, _ := e.stand(); r.Code != 404 {
		t.Fatalf("ohne Stand: %d", r.Code)
	}
	f1 := e.q.datei(regName(1, -1), mca(tc{slot: 1, ts: 1, comp: 2, data: []byte("a")}, tc{slot: 2, ts: 1, comp: 2, data: []byte("b")}), true)
	f2 := e.q.datei(regName(-3, 2), mca(tc{slot: 9, ts: 1, comp: 3, data: []byte("c")}), false)
	lvl := e.q.datei(levelDatei, levelDat(4325, "26.2"), false)
	other := e.q.datei("dimensions/minecraft/the_nether/region/r.0.0.mca", mca(tc{slot: 1, ts: 1, comp: 2, data: []byte("n")}), false)
	e.q.setze(7, "", other, f2, lvl, f1) // Mc-Version des Stands leer: kommt aus level.dat
	r, s := e.stand()
	if s.Generation != 7 || s.MCVersion != "26.2" || s.DataVersion != 4325 {
		t.Fatalf("Stand: %+v", s)
	}
	if len(s.Regionen) != 2 {
		t.Fatalf("Regionen (nur Oberwelt): %+v", s.Regionen)
	}
	if s.Regionen[0] != (regionJSON{X: -3, Z: 2, Tag: f2.SHA256, Chunks: 1}) || s.Regionen[1] != (regionJSON{X: 1, Z: -1, Tag: f1.SHA256, Chunks: 2}) {
		t.Errorf("Regionen: %+v", s.Regionen)
	}
	if r.Header().Get("X-Lod-Generation") != "7" || r.Header().Get("ETag") == "" {
		t.Errorf("Köpfe: %v", r.Header())
	}
	// Die Köpfe kamen aus den Blobs, es wurde nichts zusammengesetzt.
	if n := len(e.cacheDateien()); n != 0 {
		t.Errorf("Stand hat Cache-Dateien angelegt: %v", e.cacheDateien())
	}
	// Bedingte Anfrage.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/lod/stand", nil)
	req.Header.Set("If-None-Match", r.Header().Get("ETag"))
	e.d.Stand(rec, req, "")
	if rec.Code != 304 {
		t.Errorf("If-None-Match: %d", rec.Code)
	}
	// Wird level.dat nicht gefunden oder ist kaputt: Felder leer, kein Fehler.
	e2 := newEnv(t, nil)
	bad := e2.q.datei(levelDatei, []byte("kein nbt"), false)
	e2.q.setze(1, "", e2.q.datei(regName(0, 0), mca(), false), bad)
	if r, s := e2.stand(); r.Code != 200 || s.MCVersion != "" || s.DataVersion != 0 {
		t.Errorf("ohne Versionen: %d %+v", r.Code, s)
	}
}

func TestLevelDatLesen(t *testing.T) {
	info, err := leseLevel(bytes.NewReader(levelDat(4440, "26.2.1")))
	if err != nil || info.dataVersion != 4440 || info.mcVersion != "26.2.1" {
		t.Fatalf("%+v %v", info, err)
	}
	// Abgeschnitten, Müll, endlos tiefe Liste: Fehler statt Absturz.
	full := levelDat(1, "x")
	zr, _ := gzip.NewReader(bytes.NewReader(full))
	raw, _ := io.ReadAll(zr)
	for name, in := range map[string][]byte{
		"leer": nil, "Müll": []byte("hallo welt"), "abgeschnitten": raw[:20], "gzip kaputt": full[:len(full)/2],
		"tief": append(append(nbtName(nbtCompound, ""), nbtName(nbtList, "l")...), bytes.Repeat([]byte{nbtList, 0, 0, 0, 1}, 200)...),
	} {
		if _, err := leseLevel(bytes.NewReader(in)); err == nil {
			t.Errorf("%s: kein Fehler", name)
		}
	}
}

func TestKopfAuswahl(t *testing.T) {
	data := mca(tc{slot: 3, ts: 10, comp: 2, data: []byte("x")}, tc{slot: 1, ts: 20, comp: 2, data: []byte("y")})
	k, err := parseKopf(data)
	if err != nil {
		t.Fatal(err)
	}
	if k.zaehleChunks() != 2 {
		t.Errorf("zaehleChunks %d", k.zaehleChunks())
	}
	refs, verw := k.auswahl(int64(len(data)), -1)
	if len(refs) != 2 || verw != 0 || refs[0].index != 3 || refs[1].index != 1 { // nach Dateiposition
		t.Errorf("Auswahl: %+v %d", refs, verw)
	}
	// Einträge, die in den Kopf (Sektor 0 und 1) oder hinter das Dateiende zeigen, fallen weg.
	binary.BigEndian.PutUint32(data[4*7:], uint32(1<<8|1))
	binary.BigEndian.PutUint32(data[4*8:], uint32(0<<8|1))
	binary.BigEndian.PutUint32(data[4*9:], uint32(9999<<8|1))
	k, _ = parseKopf(data)
	if refs, verw := k.auswahl(int64(len(data)), -1); len(refs) != 2 || verw != 3 {
		t.Errorf("Auswahl mit kaputten Einträgen: %d Chunks, %d verworfen", len(refs), verw)
	}
	if _, err := parseKopf(data[:kopfBytes-1]); err == nil {
		t.Error("zu kurzer Kopf angenommen")
	}
	if _, err := leseKopf(bytes.NewReader(data), 100); err == nil {
		t.Error("kurze Datei angenommen")
	}
}

func TestEineBauenViele(t *testing.T) {
	e := newEnv(t, func(o *Optionen) { o.MaxGesamt, o.MaxJeKonto = 20, 20 })
	f, _ := e.standardRegion(true)
	gate := make(chan struct{})
	e.q.mu.Lock()
	e.q.gate[f.Recipe] = gate
	e.q.mu.Unlock()
	var wg sync.WaitGroup
	codes := make([]int, 6)
	for i := range codes {
		wg.Add(1)
		go func() { defer wg.Done(); codes[i] = e.region("a"+strconv.Itoa(i), "1", "-1", "").Code }()
	}
	time.Sleep(100 * time.Millisecond)
	close(gate)
	wg.Wait()
	for _, c := range codes {
		if c != 200 {
			t.Fatalf("Codes %v", codes)
		}
	}
	e.q.mu.Lock()
	n := e.q.opens[f.Recipe]
	e.q.mu.Unlock()
	if n != 1 {
		t.Errorf("Rezept %d-mal gelesen, erwartet 1 (ein Bauen für alle)", n)
	}
}

// pruefeGrenzen belegt Plätze (Zusammensetzen hängt am gate) und prüft, dass die
// (gesamt+1). Anfrage und die (jeKonto+1). eines Kontos mit 429 abgewiesen werden.
func pruefeGrenzen(t *testing.T, e *env, gesamt, jeKonto int) {
	t.Helper()
	if e.d.lim.gesamt != gesamt || e.d.lim.jeKonto != jeKonto {
		t.Fatalf("Begrenzer %d/%d, erwartet %d/%d", e.d.lim.gesamt, e.d.lim.jeKonto, gesamt, jeKonto)
	}
	var fs []api.FileEntry
	for i := range gesamt + 2 {
		fs = append(fs, e.q.datei(regName(i, 0), mca(tc{slot: 1, ts: 1, comp: 2, data: patterned(20+i, byte(i))}), true))
	}
	e.q.setze(1, "26.2", fs...)
	gate := make(chan struct{})
	e.q.mu.Lock()
	for _, f := range fs {
		e.q.gate[f.Recipe] = gate // Zusammensetzen hängt, die Plätze bleiben belegt
	}
	e.q.mu.Unlock()

	codes := make(chan int, gesamt+2)
	start := func(konto string, x int) { go func() { codes <- e.region(konto, strconv.Itoa(x), "0", "").Code }() }
	waitBelegt := func(n int) {
		t.Helper()
		for range 300 {
			e.d.lim.mu.Lock()
			l := e.d.lim.laufend
			e.d.lim.mu.Unlock()
			if l == n {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%d belegte Plätze nicht erreicht", n)
	}
	// Konto a belegt seine jeKonto Plätze.
	for i := range jeKonto {
		start("a", i)
	}
	waitBelegt(jeKonto)
	// Je Konto höchstens jeKonto: die nächste Anfrage von a wird abgewiesen.
	r := e.region("a", strconv.Itoa(gesamt), "0", "")
	if r.Code != http.StatusTooManyRequests || r.Header().Get("Retry-After") == "" || !strings.Contains(r.Body.String(), "error") {
		t.Fatalf("Anfrage über der Kontogrenze: %d %v", r.Code, r.Header())
	}
	// Andere Konten füllen bis gesamt auf (je Konto höchstens jeKonto) …
	belegt := jeKonto
	for k := 0; belegt < gesamt; k++ {
		konto := "k" + strconv.Itoa(k)
		for j := 0; j < jeKonto && belegt < gesamt; j++ {
			start(konto, belegt)
			belegt++
		}
	}
	waitBelegt(gesamt)
	// … danach ist die Gesamtgrenze erreicht, auch für ein neues Konto.
	if r := e.region("neu", strconv.Itoa(gesamt+1), "0", ""); r.Code != http.StatusTooManyRequests {
		t.Fatalf("Gesamtgrenze: %d", r.Code)
	}
	close(gate)
	for range gesamt {
		if c := <-codes; c != 200 {
			t.Errorf("gehaltene Anfrage: %d", c)
		}
	}
	waitBelegt(0)
	if r := e.region("a", "1", "0", ""); r.Code != 200 {
		t.Errorf("nach dem Freigeben: %d", r.Code)
	}
}

// Ohne Konfiguration gelten 8 gesamt und 3 je Konto.
func TestParallelitaetsgrenze(t *testing.T) {
	if StandardMaxGesamt != 8 || StandardMaxJeKonto != 3 {
		t.Fatalf("Standard %d/%d, erwartet 8/3", StandardMaxGesamt, StandardMaxJeKonto)
	}
	pruefeGrenzen(t, newEnv(t, nil), 8, 3)
}

// Die Grenzen sind einstellbar (lod.max_gleichzeitig, lod.max_je_konto).
func TestParallelitaetsgrenzeKonfiguriert(t *testing.T) {
	pruefeGrenzen(t, newEnv(t, func(o *Optionen) { o.MaxGesamt, o.MaxJeKonto = 3, 2 }), 3, 2)
	pruefeGrenzen(t, newEnv(t, func(o *Optionen) { o.MaxGesamt, o.MaxJeKonto = 12, 5 }), 12, 5)
}

func TestGenerationswechsel(t *testing.T) {
	e := newEnv(t, nil)
	a1 := e.q.datei(regName(0, 0), mca(tc{slot: 1, ts: 10, comp: 2, data: patterned(40, 1)}), true)
	b1 := e.q.datei(regName(1, 0), mca(tc{slot: 2, ts: 10, comp: 2, data: patterned(40, 2)}), true)
	c1 := e.q.datei(regName(2, 0), mca(tc{slot: 3, ts: 10, comp: 2, data: patterned(40, 3)}), true)
	e.q.setze(1, "26.2", a1, b1, c1)
	for _, x := range []string{"0", "1", "2"} {
		if r := e.region("a", x, "0", ""); r.Code != 200 {
			t.Fatalf("Region %s: %d", x, r.Code)
		}
	}
	if n := len(e.cacheDateien()); n != 3 {
		t.Fatalf("Cache: %v", e.cacheDateien())
	}
	_, s1 := e.stand()

	// Stand 2: a ändert sich (neuer Chunk), b verschwindet, c bleibt.
	a2 := e.q.datei(regName(0, 0), mca(tc{slot: 1, ts: 10, comp: 2, data: patterned(40, 1)}, tc{slot: 4, ts: 99, comp: 2, data: patterned(40, 4)}), true)
	e.q.setze(2, "26.2", a2, c1)
	_, s2 := e.stand()
	if s2.Generation != 2 || len(s2.Regionen) != 2 || s1.Regionen[0].Tag == s2.Regionen[0].Tag || s1.Regionen[2].Tag != s2.Regionen[1].Tag {
		t.Fatalf("Stand 2: %+v (Stand 1: %+v)", s2, s1)
	}
	// Veraltete Einträge (altes a, b) sind verworfen, c ist noch da.
	got := map[string]bool{}
	for _, n := range e.cacheDateien() {
		got[n] = true
	}
	if len(got) != 1 || !got[c1.SHA256+".mca"] {
		t.Fatalf("Cache nach dem Wechsel: %v", e.cacheDateien())
	}
	// b gibt es nicht mehr; c kommt ohne neues Zusammensetzen; a ist neu.
	if r := e.region("a", "1", "0", ""); r.Code != 404 {
		t.Errorf("verschwundene Region: %d", r.Code)
	}
	before := e.q.oeffnungen()
	if r := e.region("a", "2", "0", ""); r.Code != 200 || e.q.oeffnungen() != before {
		t.Errorf("unveränderte Region: %d, %d neue Öffnungen", r.Code, e.q.oeffnungen()-before)
	}
	r := e.region("a", "0", "0", "since=50")
	if recs := parseStrom(t, r.Body.Bytes()); r.Code != 200 || len(recs) != 1 || recs[0].x != 4 {
		t.Errorf("geänderte Region: %d %+v", r.Code, recs)
	}
	if r.Header().Get("X-Lod-Generation") != "2" {
		t.Errorf("Generation im Kopf: %v", r.Header())
	}
}

func TestCacheGrenzeUndLRU(t *testing.T) {
	// Jede Region ist rund 12 KiB; der Cache fasst zwei.
	e := newEnv(t, func(o *Optionen) { o.MaxBytes = 30 << 10 })
	var fs []api.FileEntry
	for i := range 3 {
		fs = append(fs, e.q.datei(regName(i, 0), mca(tc{slot: 1, ts: 1, comp: 2, data: patterned(3000, byte(i))}), true))
	}
	e.q.setze(1, "26.2", fs...)
	for _, x := range []string{"0", "1"} {
		e.region("a", x, "0", "")
	}
	e.region("a", "0", "0", "") // 0 ist jetzt neuer als 1
	e.region("a", "2", "0", "") // verdrängt 1
	got := map[string]bool{}
	for _, n := range e.cacheDateien() {
		got[n] = true
	}
	if len(got) != 2 || !got[fs[0].SHA256+".mca"] || !got[fs[2].SHA256+".mca"] {
		t.Fatalf("Cache: %v (erwartet Regionen 0 und 2)", e.cacheDateien())
	}
	if _, b := e.d.Belegung(); b > 30<<10 {
		t.Errorf("Belegung %d über der Grenze", b)
	}
	// Verdrängt heißt nicht verloren: die Region wird neu zusammengesetzt.
	if r := e.region("a", "1", "0", ""); r.Code != 200 || len(parseStrom(t, r.Body.Bytes())) != 1 {
		t.Errorf("neu zusammengesetzt: %d", r.Code)
	}
}

func TestCacheStartRaeumtAuf(t *testing.T) {
	dir := t.TempDir()
	key := strings.Repeat("ab", 32)
	os.WriteFile(filepath.Join(dir, ".tmp-123"), []byte("halb"), 0o600)
	os.WriteFile(filepath.Join(dir, key+".mca"), make([]byte, 100), 0o600)
	os.WriteFile(filepath.Join(dir, "fremd.txt"), []byte("x"), 0o600)
	c, err := neuerCache(dir, 1<<20, slog.Default(), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".tmp-123")); err == nil {
		t.Error("angefangene Datei nicht entfernt")
	}
	if _, err := os.Stat(filepath.Join(dir, "fremd.txt")); err != nil {
		t.Error("fremde Datei angefasst")
	}
	if n, b := c.belegung(); n != 1 || b != 100 {
		t.Errorf("Belegung %d/%d", n, b)
	}
	// Übernommene Einträge ohne Stand sind überflüssig, bis ein Stand sie nennt.
	if c.behalte(map[string]bool{}) != 1 {
		t.Error("nicht benannter Eintrag nicht verworfen")
	}
	if _, err := os.Stat(filepath.Join(dir, key+".mca")); err == nil {
		t.Error("Datei nicht gelöscht")
	}
}

func TestCacheLeserBlockiertNichtDasLoeschen(t *testing.T) {
	c, err := neuerCache(t.TempDir(), 150, slog.Default(), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	build := func(n int) func(_ context.Context, w io.Writer) error {
		return func(_ context.Context, w io.Writer) error { _, err := w.Write(make([]byte, n)); return err }
	}
	k1, k2 := strings.Repeat("1", 64), strings.Repeat("2", 64)
	t1, err := c.hole(t.Context(), k1, time.Minute, build(100))
	if err != nil {
		t.Fatal(err)
	}
	// k1 wird gelesen; k2 (100 Byte) sprengt die Grenze, k1 darf nicht gelöscht werden.
	t2, err := c.hole(t.Context(), k2, time.Minute, build(100))
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := c.belegung(); n != 2 {
		t.Fatalf("gelesener Eintrag verdrängt: %d Einträge", n)
	}
	// k1 wird überflüssig, während ein Leser ihn hält: er bleibt, bis der Leser geht.
	if c.behalte(map[string]bool{k2: true}) != 0 {
		t.Error("Eintrag mit Leser sofort verworfen")
	}
	if _, err := t1.f.Stat(); err != nil {
		t.Fatal(err)
	}
	t1.Close()
	t1.Close() // doppeltes Schließen ist harmlos
	if _, err := os.Stat(c.path(k1)); err == nil {
		t.Error("überflüssiger Eintrag nach dem Schließen nicht gelöscht")
	}
	t2.Close()
	if n, b := c.belegung(); n != 1 || b != 100 {
		t.Errorf("Belegung %d/%d", n, b)
	}
	if _, err := c.hole(t.Context(), "../../etc/passwd", time.Minute, build(1)); err == nil {
		t.Error("ungültiger Schlüssel angenommen")
	}
	// Fehler beim Bauen hinterlässt nichts.
	k3 := strings.Repeat("3", 64)
	if _, err := c.hole(t.Context(), k3, time.Minute, func(_ context.Context, w io.Writer) error {
		w.Write([]byte("halb"))
		return io.ErrUnexpectedEOF
	}); err == nil {
		t.Error("Baufehler verschluckt")
	}
	ents, _ := os.ReadDir(c.dir)
	if len(ents) != 1 {
		t.Errorf("Reste nach Baufehler: %v", ents)
	}
}

func TestWartungSperrt(t *testing.T) {
	var wartung bool
	e := newEnv(t, func(o *Optionen) { o.Gesperrt = func() bool { return wartung } })
	e.standardRegion(true)
	wartung = true
	r := e.region("a", "1", "-1", "")
	if r.Code != 503 || r.Header().Get("Retry-After") == "" {
		t.Errorf("Region in Wartung: %d", r.Code)
	}
	if r, _ := e.stand(); r.Code != 503 {
		t.Errorf("Stand in Wartung: %d", r.Code)
	}
	if n := len(e.cacheDateien()); n != 0 {
		t.Errorf("Cache in Wartung beschrieben: %v", e.cacheDateien())
	}
}

// Eine beschädigte (falsch große) Cache-Datei wird nicht ausgeliefert, sondern
// neu zusammengesetzt.
func TestCacheDateiBeschaedigt(t *testing.T) {
	e := newEnv(t, nil)
	f, _ := e.standardRegion(true)
	want := e.region("a", "1", "-1", "").Body.Bytes()
	p := filepath.Join(e.dir, f.SHA256+".mca")
	if err := os.Truncate(p, 5000); err != nil {
		t.Fatal(err)
	}
	r := e.region("a", "1", "-1", "")
	if r.Code != 200 || !bytes.Equal(r.Body.Bytes(), want) {
		t.Fatalf("nach beschädigter Cache-Datei: %d", r.Code)
	}
	if fi, err := os.Stat(p); err != nil || fi.Size() != f.Size {
		t.Errorf("Cache-Datei nicht neu angelegt: %v", err)
	}
}

// quelleMitGen ist eine quelle, die auch einzelne Generationen liest
// (wie *store.Store); hist enthält die übersprungenen Stände.
type quelleMitGen struct {
	*quelle
	hist map[int64]*api.Generation
}

func (q *quelleMitGen) Generation(worldID string, n int64) (*api.Generation, error) {
	if g := q.hist[n]; g != nil && g.WorldID == worldID {
		return g, nil
	}
	return nil, store.ErrNotFound
}

// Die Epoche bleibt über normale Zwischenstände (auch übersprungene) gleich und
// wechselt bei neuer Welt, Zurückholen (im Head oder dazwischen), Rückfall der
// Nummer, nicht prüfbarer Lücke und nach einem Neustart des Dienstes.
func TestEpoche(t *testing.T) {
	var qg *quelleMitGen
	e := newEnv(t, func(o *Optionen) {
		qg = &quelleMitGen{quelle: o.Quelle.(*quelle), hist: map[int64]*api.Generation{}}
		o.Quelle = qg
	})
	f := e.q.datei(regName(0, 0), mca(tc{slot: 1, ts: 10, comp: 2, data: patterned(40, 1)}), true)
	epoche := func(nr int64, restored *api.GenRef) string {
		t.Helper()
		e.q.setze(nr, "26.2", f)
		e.q.gen.RestoredFrom = restored
		rec, s := e.stand()
		if rec.Code != 200 || s.Generation != nr || s.Epoche == "" {
			t.Fatalf("Stand %d: %d %+v", nr, rec.Code, s)
		}
		return s.Epoche
	}
	hist := func(nr int64, restored *api.GenRef) {
		qg.hist[nr] = &api.Generation{Number: nr, WorldID: "sw1", RestoredFrom: restored}
	}

	e1 := epoche(1, nil)
	if again := epoche(1, nil); again != e1 {
		t.Errorf("derselbe Stand, andere Epoche: %q und %q", e1, again)
	}
	if e2 := epoche(2, nil); e2 != e1 {
		t.Errorf("Folgestand ändert die Epoche: %q -> %q", e1, e2)
	}
	hist(3, nil)
	hist(4, nil)
	if e5 := epoche(5, nil); e5 != e1 {
		t.Errorf("übersprungene normale Stände ändern die Epoche: %q -> %q", e1, e5)
	}
	// Zurückholen dazwischen (Stand 7, Head 8 ist ein normaler Stand danach).
	hist(6, nil)
	hist(7, &api.GenRef{WorldID: "sw1", Number: 2})
	e8 := epoche(8, nil)
	if e8 == e1 {
		t.Errorf("Zurückholen zwischen zwei Abfragen ändert die Epoche nicht")
	}
	// Zurückholen im Head.
	e9 := epoche(9, &api.GenRef{WorldID: "sw1", Number: 2})
	if e9 == e8 {
		t.Errorf("Zurückholen im Head ändert die Epoche nicht")
	}
	// Nicht prüfbare Lücke (Generation 10 und 11 nicht lesbar).
	if e12 := epoche(12, nil); e12 == e9 {
		t.Errorf("Lücke ohne lesbare Zwischenstände ändert die Epoche nicht")
	}
	// Rückfall der Nummer.
	e12 := epoche(12, nil)
	if e3 := epoche(3, nil); e3 == e12 {
		t.Errorf("fallende Nummer ändert die Epoche nicht")
	}
	// Neue Welt (Nummer direkt danach, sonst unauffällig).
	before := epoche(4, nil)
	e.q.world = "sw2"
	if w2 := epoche(5, nil); w2 == before {
		t.Errorf("neue Welt ändert die Epoche nicht")
	}
	// Neustart des Dienstes: neue Epoche, auch wenn alles andere gleich bleibt.
	d2, err := Neu(Optionen{Verzeichnis: e.dir, Quelle: qg, Jetzt: func() time.Time { return time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	d2.Stand(rec, httptest.NewRequest(http.MethodGet, "/v1/lod/stand", nil), "")
	var s standJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil || s.Epoche == "" || s.Epoche == epoche(5, nil) {
		t.Errorf("Neustart: %v %+v", err, s)
	}
}

// Ohne Leser für einzelne Generationen und bei einer zu großen Lücke gilt bei
// übersprungenen Generationen vorsichtshalber eine neue Epoche.
func TestEpocheLueckeUnpruefbar(t *testing.T) {
	// ohne Leser
	e := newEnv(t, nil)
	f := e.q.datei(regName(0, 0), mca(tc{slot: 1, ts: 10, comp: 2, data: patterned(40, 1)}), true)
	ep := func(e *env, nr int64) string {
		t.Helper()
		e.q.setze(nr, "26.2", f)
		_, s := e.stand()
		return s.Epoche
	}
	a, b, c := ep(e, 1), ep(e, 2), ep(e, 4)
	if a != b || b == c {
		t.Errorf("ohne Leser: Folgestand %q/%q (gleich erwartet), Lücke %q (anders erwartet)", a, b, c)
	}
	// mit Leser, aber Lücke über der Grenze
	var qg *quelleMitGen
	e2 := newEnv(t, func(o *Optionen) {
		qg = &quelleMitGen{quelle: o.Quelle.(*quelle), hist: map[int64]*api.Generation{}}
		o.Quelle = qg
	})
	for n := int64(2); n < 700; n++ {
		qg.hist[n] = &api.Generation{Number: n, WorldID: "sw1"}
	}
	x := ep(e2, 1)
	if y := ep(e2, 1+maxZwischenStaende); y != x { // genau an der Grenze: geprüft, unauffällig
		t.Errorf("Lücke an der Grenze: %q -> %q", x, y)
	}
	if z := ep(e2, 2+2*maxZwischenStaende); z == x {
		t.Errorf("Lücke über der Grenze ändert die Epoche nicht")
	}
}

var _ generationLeser = (*store.Store)(nil) // der echte Speicher kann übersprungene Generationen lesen
