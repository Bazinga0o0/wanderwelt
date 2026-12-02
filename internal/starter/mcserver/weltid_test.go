package mcserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/deps"
)

func TestValidWeltID(t *testing.T) {
	gut := []string{"20261201T120000Z-ab12cd34", strings.Repeat("a", 32), "ABCDEFGH", "a_b-c_d-e", strings.Repeat("x", 64), strings.Repeat("x", 8)}
	for _, s := range gut {
		if !ValidWeltID(s) {
			t.Errorf("%q sollte gültig sein", s)
		}
	}
	schlecht := []string{"", "abcdefg", strings.Repeat("x", 65), "abcd efgh", "abcdefgh\n", "../abcdefg", "ab/cdefgh", `ab\cdefgh`, "abcdefg.", "abcdefgä", "abcdefg\x00", "abcdefg:1"}
	for _, s := range schlecht {
		if ValidWeltID(s) {
			t.Errorf("%q sollte ungültig sein", s)
		}
	}
}

func weltIDPfad(dir string) string { return filepath.Join(dir, "world", WeltIDDatei) }

// Fehlt die Datei, entsteht sie mit der Weltkennung des Stands (plus Zeilenumbruch).
func TestEnsureWeltIDSchreibtHint(t *testing.T) {
	dir := t.TempDir()
	hint := "20261201T120000Z-ab12cd34"
	id, created, err := ensureWeltID(dir, "world", hint)
	if err != nil || !created || id != hint {
		t.Fatalf("id=%q created=%v err=%v", id, created, err)
	}
	if got := readFile(t, weltIDPfad(dir)); got != hint+"\n" {
		t.Fatalf("Datei: %q", got)
	}
}

// Ohne brauchbaren Vorschlag: 128 Bit Zufall als 32 Hex-Zeichen, jedes Mal anders.
func TestEnsureWeltIDZufallOhneHint(t *testing.T) {
	seen := map[string]bool{}
	for _, hint := range []string{"", "kurz", "../../x/y/z/w", strings.Repeat("a", 65)} {
		dir := t.TempDir()
		id, created, err := ensureWeltID(dir, "world", hint)
		if err != nil || !created {
			t.Fatalf("hint %q: created=%v err=%v", hint, created, err)
		}
		if len(id) != 32 || !ValidWeltID(id) || strings.Trim(id, "0123456789abcdef") != "" {
			t.Fatalf("hint %q: id %q ist keine 32-stellige Hex-ID", hint, id)
		}
		if seen[id] {
			t.Fatalf("ID %q doppelt", id)
		}
		seen[id] = true
		if got := readFile(t, weltIDPfad(dir)); got != id+"\n" {
			t.Fatalf("Datei: %q", got)
		}
	}
}

// Eine vorhandene Datei bleibt unverändert, auch mit anderem Vorschlag und auch
// wenn ihr Inhalt keine gültige ID ist.
func TestEnsureWeltIDUeberschreibtNie(t *testing.T) {
	for _, inhalt := range []string{"eigene-id-12345678\n", "eigene-id-12345678", "", "kaputt\x00\xff", strings.Repeat("z", 1000)} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "world"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(weltIDPfad(dir), []byte(inhalt), 0o644); err != nil {
			t.Fatal(err)
		}
		id, created, err := ensureWeltID(dir, "world", "20261201T120000Z-ab12cd34")
		if err != nil || created || id != "" {
			t.Fatalf("id=%q created=%v err=%v", id, created, err)
		}
		if got := readFile(t, weltIDPfad(dir)); got != inhalt {
			t.Fatalf("Datei verändert: %q statt %q", got, inhalt)
		}
	}
}

// Ist der Zielpfad ein Ordner, wird nichts angefasst und ein Fehler gemeldet.
func TestEnsureWeltIDZielIstOrdner(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(weltIDPfad(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, created, err := ensureWeltID(dir, "world", ""); err == nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if fi, err := os.Stat(weltIDPfad(dir)); err != nil || !fi.IsDir() {
		t.Fatalf("Ordner verändert: %v", err)
	}
}

// Ein Link als Weltordner (aus dem Server-Ordner heraus) wird nicht benutzt.
func TestEnsureWeltIDLinkAlsWeltordner(t *testing.T) {
	dir := t.TempDir()
	draussen := t.TempDir()
	if err := os.Symlink(draussen, filepath.Join(dir, "world")); err != nil {
		t.Skipf("Symlinks nicht möglich: %v", err)
	}
	if _, created, err := ensureWeltID(dir, "world", ""); err == nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if es, _ := os.ReadDir(draussen); len(es) != 0 {
		t.Fatalf("außerhalb geschrieben: %v", es)
	}
}

// Atomar: nach dem Schreiben bleibt keine Temp-Datei im Weltordner liegen, und die
// Datei hat nie einen Zwischenzustand (hier: nur der Endzustand ist vorhanden).
func TestEnsureWeltIDKeineTempDateien(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := ensureWeltID(dir, "world", ""); err != nil {
		t.Fatal(err)
	}
	es, err := os.ReadDir(filepath.Join(dir, "world"))
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 || es[0].Name() != WeltIDDatei {
		names := []string{}
		for _, e := range es {
			names = append(names, e.Name())
		}
		t.Fatalf("Weltordner enthält %v", names)
	}
}

// Die Temp-Datei des atomaren Schreibens passt zum Muster, das der Stand (worldsync)
// ausschließt (.wanderwelt-*.tmp): ein Absturz mittendrin schickt keinen Müll mit.
func TestWeltIDTempNameWirdVomStandIgnoriert(t *testing.T) {
	tmp, err := os.CreateTemp(t.TempDir(), "."+WeltIDDatei+".*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	defer tmp.Close()
	ok, err := filepath.Match(".wanderwelt-*.tmp", filepath.Base(tmp.Name()))
	if err != nil || !ok {
		t.Fatalf("%q passt nicht zu .wanderwelt-*.tmp", filepath.Base(tmp.Name()))
	}
}

// Zweiter Aufruf (nächster Start): Datei bleibt, nichts wird neu angelegt.
func TestEnsureWeltIDZweiterStartGleich(t *testing.T) {
	dir := t.TempDir()
	id1, created, err := ensureWeltID(dir, "world", "")
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	vorher := readFile(t, weltIDPfad(dir))
	if _, created, err := ensureWeltID(dir, "world", "20261201T120000Z-ab12cd34"); err != nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if got := readFile(t, weltIDPfad(dir)); got != vorher || got != id1+"\n" {
		t.Fatalf("Datei: %q", got)
	}
}

// Prepare trägt die ID ein (Vorschlag aus WorldID), lässt eine vorhandene stehen und
// startet auch dann, wenn das Eintragen scheitert.
func TestPrepareSchreibtWeltID(t *testing.T) {
	root, java, jar := prepareDateien(t)
	srv := filepath.Join(root, "srv")
	prep := func() error {
		return (&fabric{}).Prepare(t.Context(), PrepareInput{
			Dir:     srv,
			WorldID: "20261201T120000Z-ab12cd34",
			Paths:   &deps.Paths{Java: java, FabricServerJar: jar},
			Profile: api.Profile{XmxMB: minXmxMB},
		})
	}
	if err := prep(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, weltIDPfad(srv)); got != "20261201T120000Z-ab12cd34\n" {
		t.Fatalf("Datei: %q", got)
	}
	if err := os.WriteFile(weltIDPfad(srv), []byte("andere-id-12345678\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := prep(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, weltIDPfad(srv)); got != "andere-id-12345678\n" {
		t.Fatalf("vorhandene ID überschrieben: %q", got)
	}
	// Ziel ist ein Ordner: Eintragen scheitert, Prepare nicht.
	srv2 := filepath.Join(root, "srv2")
	if err := os.MkdirAll(weltIDPfad(srv2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (&fabric{}).Prepare(t.Context(), PrepareInput{
		Dir: srv2, Paths: &deps.Paths{Java: java, FabricServerJar: jar}, Profile: api.Profile{XmxMB: minXmxMB},
	}); err != nil {
		t.Fatalf("Prepare scheitert wegen der Welt-ID: %v", err)
	}
}
