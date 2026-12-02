package launcherprofile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPruefe(t *testing.T) {
	for _, c := range []struct {
		loader, mc, roh string
		ok              bool
		grund           string
	}{
		{"fabric", "26.2", "", true, ""},
		{"vanilla", "26.2", "", false, "Loader: Vanilla"},
		{"fabric", "1.21.4", "", false, "Minecraft 1.21.4 statt 26.2"},
		{"vanilla", "1.21", "", false, "Loader: Vanilla, Minecraft 1.21 statt 26.2"},
		{"fabric", "", "", false, "Version unbekannt"},
		{"vanilla", "", "latest-release", false, "Loader: Vanilla, Version unbekannt (latest-release)"},
		{"", "26.2", "", false, "Loader unbekannt"},
		{"", "", "", false, "Loader unbekannt, Version unbekannt"},
		{"neoforge", "26.2", "", false, "Loader: NeoForge"},
		{"quilt", "26.2", "", false, "Loader: Quilt"},
		{"forge", "26.2", "", false, "Loader: Forge"},
		{"exotisch", "26.2", "", false, "Loader: Exotisch"},
		// Streng: nur genau die Zielversion.
		{"fabric", "26.2.1", "", false, "Minecraft 26.2.1 statt 26.2"},
		{"fabric", "26.20", "", false, "Minecraft 26.20 statt 26.2"},
	} {
		ok, grund := pruefe(c.loader, c.mc, c.roh, "26.2")
		if ok != c.ok || grund != c.grund {
			t.Errorf("pruefe(%q,%q,%q) = %v %q, erwartet %v %q", c.loader, c.mc, c.roh, ok, grund, c.ok, c.grund)
		}
	}
}

func TestOptsStandardwerte(t *testing.T) {
	t.Setenv("APPDATA", `C:\Daten\Roaming`)
	t.Setenv("LOCALAPPDATA", `C:\Daten\Local`)
	t.Setenv("WANDERWELT_MINECRAFT_DIR", "")
	t.Setenv("THESEUS_CONFIG_DIR", "")
	o := Opts{}.aufgeloest()
	if o.Zielversion != StandardZielversion || StandardZielversion != "26.2" {
		t.Errorf("Zielversion %q", o.Zielversion)
	}
	for name, got := range map[string]string{
		"MinecraftDir": o.MinecraftDir, "LabyDir": o.LabyDir, "ModrinthDir": o.ModrinthDir,
	} {
		if !strings.HasPrefix(got, `C:\Daten\Roaming`) {
			t.Errorf("%s = %q, soll unter APPDATA liegen", name, got)
		}
	}
	if filepath.Base(o.MinecraftDir) != ".minecraft" || filepath.Base(o.LabyDir) != "LabyMod" || filepath.Base(o.ModrinthDir) != "ModrinthApp" {
		t.Errorf("Ordnernamen: %q %q %q", o.MinecraftDir, o.LabyDir, o.ModrinthDir)
	}

	// Umgebungsvariablen der Tools gelten nur, wenn AppData nicht eingesetzt ist.
	t.Setenv("WANDERWELT_MINECRAFT_DIR", `D:\mc`)
	t.Setenv("THESEUS_CONFIG_DIR", `D:\mr`)
	o = Opts{}.aufgeloest()
	if o.MinecraftDir != `D:\mc` || o.ModrinthDir != `D:\mr` {
		t.Errorf("Umgebung: %q %q", o.MinecraftDir, o.ModrinthDir)
	}
	o = Opts{AppData: `E:\X`}.aufgeloest()
	if strings.HasPrefix(o.MinecraftDir, "D:") || strings.HasPrefix(o.ModrinthDir, "D:") {
		t.Errorf("mit AppData darf die Umgebung nicht durchschlagen: %q %q", o.MinecraftDir, o.ModrinthDir)
	}
}

// Ohne Daten: alle drei Launcher "nicht gefunden", Reihenfolge fest, kein Panic.
func TestErkennenLeer(t *testing.T) {
	r := Erkennen(testOpts(t))
	if len(r) != 3 || r[0].Launcher != Standard || r[1].Launcher != Modrinth || r[2].Launcher != Laby {
		t.Fatalf("Reihenfolge/Anzahl: %+v", r)
	}
	for _, e := range r {
		if e.Gefunden || len(e.Profile) != 0 || e.Hinweis == "" {
			t.Errorf("%s: %+v", e.Launcher, e)
		}
	}
}

// Alle drei zusammen, mit einer eigenen Zielversion.
func TestErkennenAlleDrei(t *testing.T) {
	o := testOpts(t)
	o.Zielversion = "1.21.4"
	schreibe(t, filepath.Join(o.AppData, ".minecraft", "launcher_profiles.json"),
		`{"profiles":{"a":{"name":"Eins","lastVersionId":"1.21.4"}}}`)
	schreibe(t, filepath.Join(o.AppData, "LabyMod", "instances.json"),
		`{"formatVersion":1,"instances":[{"uid":"u1","name":"L","components":[{"uid":"net.minecraft","version":"1.21.4"}],"labyModLoader":"fabric","separateGameDirectory":true,"gameDirectory":"X"}]}`)
	r := Erkennen(o)
	erwarte(t, profilMit(t, r[0], "a"), false, "Loader: Vanilla")
	erwarte(t, profilMit(t, r[2], "u1"), true, "")
}

// Echter Lauf gegen das System dieses PCs; nur mit WANDERWELT_ECHTTEST=1 und
// nur lesend. Gibt aus, was erkannt wird.
func TestEchtesSystem(t *testing.T) {
	if os.Getenv("WANDERWELT_ECHTTEST") != "1" {
		t.Skip("WANDERWELT_ECHTTEST=1 setzen, um das echte System zu prüfen")
	}
	for _, e := range Erkennen(Opts{}) {
		t.Logf("%s: gefunden=%v profile=%d fabricFehlt=%v hinweis=%q", e.Launcher, e.Gefunden, len(e.Profile), e.FabricFehlt, e.Hinweis)
		for _, p := range e.Profile {
			_, err := os.Stat(p.ModsOrdner)
			t.Logf("  %-30s id=%-12.12s mc=%-12s loader=%-8s geteilt=%-5v kompatibel=%-5v grund=%q modsOrdnerVorhanden=%v hinweis=%q",
				p.Name, p.ID, p.MCVersion, p.Loader, p.Geteilt, p.Kompatibel, p.Grund, err == nil && p.ModsOrdner != "", p.Hinweis)
		}
	}
}

// Nichts davon darf je Zugangsdaten enthalten.
func keinGeheimnis(t *testing.T, e []Erkannt, geheim ...string) {
	t.Helper()
	s := fmt.Sprintf("%+v", e)
	for _, g := range geheim {
		if strings.Contains(s, g) {
			t.Errorf("Ergebnis enthält %q", g)
		}
	}
}
