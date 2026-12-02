package modlib

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// jarBytes baut eine Jar-Datei mit fabric.mod.json (id, version) und etwas
// Füllung (damit verschiedene Versionen verschiedene Hashes haben).
func jarBytes(t testing.TB, modID, version, fuellung string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("fabric.mod.json")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(w, `{"schemaVersion":1,"id":%q,"version":%q,"name":%q}`, modID, version, strings.ToUpper(modID))
	w, _ = zw.Create("data/füllung.txt")
	io.WriteString(w, fuellung)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha(b []byte) string {
	h := sha512.Sum512(b)
	return hex.EncodeToString(h[:])
}

// testMod beschreibt eine Mod des Testkatalogs samt ihrer Bytes.
type testMod struct {
	api.ClientMod
	Bytes []byte
}

// neueMod baut einen Katalogeintrag mit Jar (gültiger Hash, Größe, URL).
func neueMod(t testing.TB, id, modID, version string, abh ...string) testMod {
	t.Helper()
	b := jarBytes(t, modID, version, id+version)
	return testMod{ClientMod: api.ClientMod{
		ID: id, Name: strings.ToUpper(id[:1]) + id[1:], Kategorie: api.KategorieKern, MCVersion: "26.2", Version: version,
		URL:    "https://cdn.modrinth.com/data/XXXXXXXX/versions/YYYYYYYY/" + id + "-" + version + ".jar",
		SHA512: sha(b), Size: int64(len(b)), AbhaengigVon: abh, Voreinstellung: "an", ModID: modID, Loader: "fabric",
	}, Bytes: b}
}

// testKatalog: Fabric API <- Sodium <- Nvidium (nvidia), Fabric API <- DH <- lodsync.
type testKatalog struct {
	Mods []testMod
}

func (k testKatalog) Katalog() []api.ClientMod {
	var out []api.ClientMod
	for _, m := range k.Mods {
		out = append(out, m.ClientMod)
	}
	return out
}

func (k testKatalog) mod(id string) *testMod {
	for i := range k.Mods {
		if k.Mods[i].ID == id {
			return &k.Mods[i]
		}
	}
	return nil
}

func standardKatalog(t testing.TB) testKatalog {
	fab := neueMod(t, "fabric-api", "fabric-api", "0.161.0+26.2")
	sod := neueMod(t, "sodium", "sodium", "0.9.2", "fabric-api")
	nv := neueMod(t, "nvidium", "nvidium", "0.4.4-beta6", "sodium")
	nv.Bedingung = api.BedingungNvidia
	dh := neueMod(t, "distanthorizons", "distanthorizons", "3.3.3", "fabric-api")
	lod := neueMod(t, "lodsync", "wanderwelt-lodsync", "0.2.0", "fabric-api", "distanthorizons")
	lod.URL = "wanderwelt:wanderwelt-lodsync-26.2-0.2.0.jar"
	lod.Kategorie = api.KategorieWanderwelt
	return testKatalog{Mods: []testMod{fab, sod, nv, dh, lod}}
}

// fakeHoler liefert die Bytes der Testmods; Hooks erlauben Fehler und
// Unterbrechungen.
type fakeHoler struct {
	mu     sync.Mutex
	k      testKatalog
	Zaehl  map[string]int // Aufrufe je Mod-ID
	Fehler func(id string, versuch int) error
	Mitten func(id string) io.Reader // ersetzt den Körper
	Ueber  map[string][]byte         // überschreibt die Bytes einer ID
}

func neuerHoler(k testKatalog) *fakeHoler { return &fakeHoler{k: k, Zaehl: map[string]int{}} }

func (h *fakeHoler) Hole(ctx context.Context, m api.ClientMod) (io.ReadCloser, int64, error) {
	h.mu.Lock()
	h.Zaehl[m.ID]++
	n := h.Zaehl[m.ID]
	fehler, mitten, ueber := h.Fehler, h.Mitten, h.Ueber[m.ID]
	h.mu.Unlock()
	if fehler != nil {
		if err := fehler(m.ID, n); err != nil {
			return nil, 0, err
		}
	}
	if mitten != nil {
		if r := mitten(m.ID); r != nil {
			return io.NopCloser(r), -1, nil
		}
	}
	tm := h.k.mod(m.ID)
	if tm == nil {
		return nil, 0, Dauerhaft(fmt.Errorf("unbekannt %s", m.ID))
	}
	b := tm.Bytes
	if ueber != nil {
		b = ueber
	}
	return io.NopCloser(bytes.NewReader(b)), int64(len(b)), nil
}

func (h *fakeHoler) zaehler(id string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Zaehl[id]
}

// testVerwalter: ohne echte Wartezeit.
func testVerwalter(h Holer) *Verwalter {
	v := NeuerVerwalter(h)
	v.Schlaf = func(ctx context.Context, d time.Duration) error { return ctx.Err() }
	return v
}

// ordner liefert einen frischen Mods-Ordner (echtes Verzeichnis).
func ordner(t testing.TB) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "mods")
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func schreibe(t testing.TB, ordner, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(ordner, name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// namen listet die Dateinamen des Ordners sortiert (ohne die Liste).
func namen(t testing.TB, ordner string) []string {
	t.Helper()
	es, err := os.ReadDir(ordner)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func ohneListe(ns []string) []string {
	var out []string
	for _, n := range ns {
		if n != ListeName {
			out = append(out, n)
		}
	}
	return out
}

// fuehreAus plant und wendet an (wie die Instanz es täte).
func fuehreAus(t testing.TB, v *Verwalter, ordner string, k testKatalog, bed Bedingungen, ausw Auswahl) (*Plan, *Ergebnis, error) {
	t.Helper()
	ctx := context.Background()
	p, err := v.Planen(ctx, ordner, "26.2", k.Katalog(), bed, ausw)
	if err != nil {
		t.Fatalf("Planen: %v", err)
	}
	res, err := v.Anwenden(ctx, ordner, "26.2", k.Katalog(), bed, ausw, p.Signatur, nil)
	return p, res, err
}

func arten(p *Plan) []string {
	var out []string
	for _, a := range p.Aktionen {
		out = append(out, a.Art+":"+a.ID)
	}
	return out
}

func gleichListe(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func hashDatei(t testing.TB, p string) string {
	t.Helper()
	h, err := HashDatei(p)
	if err != nil {
		t.Fatal(err)
	}
	return h
}
