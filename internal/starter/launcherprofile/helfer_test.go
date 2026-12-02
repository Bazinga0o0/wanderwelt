package launcherprofile

import (
	"os"
	"path/filepath"
	"testing"
)

// schreibe legt eine Datei samt Ordnern an.
func schreibe(t *testing.T, pfad, inhalt string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(pfad), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pfad, []byte(inhalt), 0o644); err != nil {
		t.Fatal(err)
	}
}

// testOpts liefert Opts, die vollständig auf ein frisches Verzeichnis zeigen
// (mit Umlaut und Leerzeichen im "Benutzernamen"), und schaltet die
// Umgebungsvariablen weg, damit nie das echte Profil gelesen wird.
func testOpts(t *testing.T) Opts {
	t.Helper()
	t.Setenv("APPDATA", filepath.Join(t.TempDir(), "leer"))
	t.Setenv("LOCALAPPDATA", filepath.Join(t.TempDir(), "leer"))
	t.Setenv("WANDERWELT_MINECRAFT_DIR", "")
	t.Setenv("THESEUS_CONFIG_DIR", "")
	home := filepath.Join(t.TempDir(), "Jörg Müller")
	app := filepath.Join(home, "AppData", "Roaming")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	return Opts{
		AppData:      app,
		LocalAppData: filepath.Join(home, "AppData", "Local"),
		TempDir:      t.TempDir(),
	}
}

// profilMit sucht ein Profil nach ID.
func profilMit(t *testing.T, e Erkannt, id string) Profil {
	t.Helper()
	for _, p := range e.Profile {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("Profil %q fehlt in %+v", id, e.Profile)
	return Profil{}
}

func erwarte(t *testing.T, p Profil, kompatibel bool, grund string) {
	t.Helper()
	if p.Kompatibel != kompatibel || p.Grund != grund {
		t.Errorf("Profil %q: Kompatibel=%v Grund=%q, erwartet %v %q", p.ID, p.Kompatibel, p.Grund, kompatibel, grund)
	}
}
