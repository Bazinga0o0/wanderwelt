package launcherprofile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const geheimToken = "GEHEIM-ACCESS-TOKEN-4711"

// eigenDir ist ein absoluter eigener Spielordner (auf jedem System absolut).
func eigenDir(o Opts) string { return filepath.Join(o.AppData, "Eigene Spiele", "Mein Ordner") }

// standardFixture legt einen anonymisierten .minecraft-Ordner an.
func standardFixture(t *testing.T, o Opts) string {
	t.Helper()
	mc := filepath.Join(o.AppData, ".minecraft")
	schreibe(t, filepath.Join(mc, "launcher_profiles.json"), "\uFEFF"+`{
  "authenticationDatabase": {"abc": {"accessToken": "`+geheimToken+`", "username": "geheim@example.org"}},
  "clientToken": "`+geheimToken+`",
  "profiles": {
    "p-fabric":  {"name": "Fabric 26.2", "type": "custom", "lastVersionId": "fabric-loader-0.20.1-26.2"},
    "p-fabric-alt": {"name": "Fabric 1.21.4", "type": "custom", "lastVersionId": "fabric-loader-0.16.10-1.21.4"},
    "p-vanilla": {"name": "Vanilla 26.2", "type": "custom", "lastVersionId": "26.2"},
    "p-alt":     {"name": "Vanilla 1.21", "type": "custom", "lastVersionId": "1.21"},
    "p-latest":  {"name": "", "type": "latest-release", "lastVersionId": "latest-release"},
    "p-snap":    {"name": "", "type": "latest-snapshot", "lastVersionId": "latest-snapshot"},
    "p-forge":   {"name": "Forge", "type": "custom", "lastVersionId": "1.20.1-forge-47.2.0"},
    "p-eigen":   {"name": "Mit Ordner", "type": "custom", "lastVersionId": "fabric-loader-0.20.1-26.2", "gameDir": "`+strings.ReplaceAll(eigenDir(o), `\`, `\\`)+`"},
    "p-gleich":  {"name": "Gleicher Ordner", "type": "custom", "lastVersionId": "26.2", "gameDir": "`+strings.ReplaceAll(mc, `\`, `\\`)+`"},
    "p-fehlt":   {"name": "Ohne Versionsdatei", "type": "custom", "lastVersionId": "mein-eigenbau"},
    "p-leer":    {"name": "Ohne Version", "type": "custom"},
    "p-pfad":    {"name": "Pfadtrick", "type": "custom", "lastVersionId": "..\\..\\evil"},
    "p-kaputt":  "kein Objekt",
    "p-ohnename": {"type": "custom", "lastVersionId": "26.2"}
  },
  "settings": {"enableSnapshots": false},
  "version": 3
}`)
	// Versionsdateien: Fabric 26.2 (mit inheritsFrom), Vanilla ohne.
	v := func(id, inhalt string) {
		schreibe(t, filepath.Join(mc, "versions", id, id+".json"), inhalt)
	}
	v("fabric-loader-0.20.1-26.2", `{"id":"fabric-loader-0.20.1-26.2","inheritsFrom":"26.2","libraries":[{"name":"net.fabricmc:fabric-loader:0.20.1"}]}`)
	v("fabric-loader-0.16.10-1.21.4", `{"id":"fabric-loader-0.16.10-1.21.4","inheritsFrom":"1.21.4"}`)
	v("26.2", `{"id":"26.2","libraries":[{"name":"org.lwjgl:lwjgl:3.3.3"}]}`)
	v("1.20.1-forge-47.2.0", `{"id":"1.20.1-forge-47.2.0","inheritsFrom":"1.20.1","libraries":[{"name":"net.minecraftforge:forge:47.2.0"}]}`)
	return mc
}

func TestStandardProfile(t *testing.T) {
	o := testOpts(t)
	mc := standardFixture(t, o)
	e := Erkennen(o)[0]

	if !e.Gefunden || e.FabricFehlt {
		t.Fatalf("Gefunden=%v FabricFehlt=%v Hinweis=%q", e.Gefunden, e.FabricFehlt, e.Hinweis)
	}
	// p-kaputt (kein Objekt) wird übergangen und gemeldet.
	if !strings.Contains(e.Hinweis, "1 Profil nicht lesbar") {
		t.Errorf("Hinweis = %q", e.Hinweis)
	}
	if n := len(e.Profile); n != 13 {
		t.Errorf("%d Profile, erwartet 13: %+v", n, e.Profile)
	}

	p := profilMit(t, e, "p-fabric")
	erwarte(t, p, true, "")
	if p.MCVersion != "26.2" || p.Loader != LoaderFabric || !p.Geteilt || p.Name != "Fabric 26.2" ||
		p.ModsOrdner != filepath.Join(mc, "mods") || p.Launcher != Standard {
		t.Errorf("p-fabric: %+v", p)
	}
	p = profilMit(t, e, "p-fabric-alt")
	erwarte(t, p, false, "Minecraft 1.21.4 statt 26.2")
	if p.Loader != LoaderFabric || p.MCVersion != "1.21.4" {
		t.Errorf("p-fabric-alt: %+v", p)
	}
	p = profilMit(t, e, "p-vanilla")
	erwarte(t, p, false, "Loader: Vanilla")
	if p.MCVersion != "26.2" || p.Loader != LoaderVanilla {
		t.Errorf("p-vanilla: %+v", p)
	}
	erwarte(t, profilMit(t, e, "p-alt"), false, "Loader: Vanilla, Minecraft 1.21 statt 26.2")

	p = profilMit(t, e, "p-latest")
	erwarte(t, p, false, "Loader: Vanilla, Version unbekannt (latest-release)")
	if p.MCVersion != "" || p.Name != "Neueste Version" {
		t.Errorf("p-latest: %+v", p)
	}
	p = profilMit(t, e, "p-snap")
	erwarte(t, p, false, "Loader: Vanilla, Version unbekannt (latest-snapshot)")
	if p.Name != "Neuester Snapshot" {
		t.Errorf("p-snap: %+v", p)
	}

	p = profilMit(t, e, "p-forge")
	erwarte(t, p, false, "Loader: Forge, Minecraft 1.20.1 statt 26.2")

	// Eigener Spielordner: nicht geteilt, Mods dort.
	p = profilMit(t, e, "p-eigen")
	erwarte(t, p, true, "")
	if p.Geteilt || p.ModsOrdner != filepath.Join(eigenDir(o), "mods") {
		t.Errorf("p-eigen: %+v", p)
	}
	// gameDir = .minecraft zählt als geteilt.
	p = profilMit(t, e, "p-gleich")
	if !p.Geteilt || p.ModsOrdner != filepath.Join(mc, "mods") {
		t.Errorf("p-gleich: %+v", p)
	}

	// Unbekannte Version, auch ohne Versionsdatei: kein Panic, kein Raten.
	erwarte(t, profilMit(t, e, "p-fehlt"), false, "Loader unbekannt, Version unbekannt")
	erwarte(t, profilMit(t, e, "p-leer"), false, "Loader unbekannt, Version unbekannt")
	// lastVersionId darf nicht aus versions heraus zeigen.
	p = profilMit(t, e, "p-pfad")
	erwarte(t, p, false, "Loader unbekannt, Version unbekannt")
	// Name fehlt: Schlüssel.
	if p := profilMit(t, e, "p-ohnename"); p.Name != "p-ohnename" {
		t.Errorf("p-ohnename: %+v", p)
	}

	keinGeheimnis(t, Erkennen(o), geheimToken, "geheim@example.org")

	// Sortiert nach Name.
	for i := 1; i < len(e.Profile); i++ {
		if profilKleiner(e.Profile[i], e.Profile[i-1]) {
			t.Errorf("nicht sortiert: %q vor %q", e.Profile[i-1].Name, e.Profile[i].Name)
		}
	}
}

func TestStandardFabricFehlt(t *testing.T) {
	o := testOpts(t)
	mc := standardFixture(t, o)
	if err := os.RemoveAll(filepath.Join(mc, "versions", "fabric-loader-0.20.1-26.2")); err != nil {
		t.Fatal(err)
	}
	e := Erkennen(o)[0]
	if !e.FabricFehlt || !strings.Contains(e.Hinweis, "Fabric für 26.2 fehlt") {
		t.Errorf("FabricFehlt=%v Hinweis=%q", e.FabricFehlt, e.Hinweis)
	}
	// Das 1.21.4-Fabric zählt nicht für 26.2; ohne Versionsdatei ebenfalls nicht.
	schreibe(t, filepath.Join(mc, "versions", "fabric-loader-0.20.1-26.2", "ohne-json.txt"), "x")
	if e := Erkennen(o)[0]; !e.FabricFehlt {
		t.Errorf("Ordner ohne <id>.json darf nicht zählen")
	}
	// Mit eigener Zielversion: 1.21.4 ist vorhanden.
	o.Zielversion = "1.21.4"
	if e := Erkennen(o)[0]; e.FabricFehlt {
		t.Errorf("Fabric für 1.21.4 ist vorhanden: %q", e.Hinweis)
	}
}

func TestStandardKaputtUndFehlend(t *testing.T) {
	// Ordner fehlt ganz.
	o := testOpts(t)
	e := Erkennen(o)[0]
	if e.Gefunden || e.Hinweis != "Minecraft-Ordner nicht gefunden" || e.FabricFehlt {
		t.Errorf("ohne Ordner: %+v", e)
	}

	// Ordner da, Launcher nie gestartet.
	mc := filepath.Join(o.AppData, ".minecraft")
	if err := os.MkdirAll(mc, 0o755); err != nil {
		t.Fatal(err)
	}
	e = Erkennen(o)[0]
	if e.Gefunden || !strings.Contains(e.Hinweis, "einmal starten") {
		t.Errorf("ohne Datei: %+v", e)
	}

	// Kaputtes JSON, abgeschnittenes JSON, falsche Form, leere Datei.
	for name, inhalt := range map[string]string{
		"kaputt":       `{"profiles": {`,
		"muell":        "\x00\x01\x02 kein json",
		"liste":        `[1,2,3]`,
		"profilesText": `{"profiles": "text"}`,
		"leer":         ``,
	} {
		schreibe(t, filepath.Join(mc, "launcher_profiles.json"), inhalt)
		e = Erkennen(o)[0]
		if len(e.Profile) != 0 || e.Hinweis == "" || !e.Gefunden {
			t.Errorf("%s: %+v", name, e)
		}
	}
	// Kaputtes JSON nennt den Grund ohne Pfad.
	schreibe(t, filepath.Join(mc, "launcher_profiles.json"), `{"profiles": {`)
	if h := Erkennen(o)[0].Hinweis; !strings.Contains(h, "ungültiges JSON") || strings.Contains(h, o.AppData) {
		t.Errorf("Hinweis %q", h)
	}

	// Gültig, aber ohne profiles.
	schreibe(t, filepath.Join(mc, "launcher_profiles.json"), `{"version": 3}`)
	e = Erkennen(o)[0]
	if !e.Gefunden || len(e.Profile) != 0 {
		t.Errorf("ohne profiles: %+v", e)
	}

	// Kaputte Versionsdatei: Name entscheidet weiter, sonst unbekannt.
	schreibe(t, filepath.Join(mc, "launcher_profiles.json"),
		`{"profiles":{"a":{"name":"A","lastVersionId":"fabric-loader-0.20.1-26.2"},"b":{"name":"B","lastVersionId":"eigen"}}}`)
	schreibe(t, filepath.Join(mc, "versions", "fabric-loader-0.20.1-26.2", "fabric-loader-0.20.1-26.2.json"), `{kaputt`)
	schreibe(t, filepath.Join(mc, "versions", "eigen", "eigen.json"), `{kaputt`)
	e = Erkennen(o)[0]
	erwarte(t, profilMit(t, e, "a"), true, "")
	erwarte(t, profilMit(t, e, "b"), false, "Loader unbekannt, Version unbekannt")
}

func TestStandardStoreDatei(t *testing.T) {
	o := testOpts(t)
	mc := filepath.Join(o.AppData, ".minecraft")
	schreibe(t, filepath.Join(mc, "launcher_profiles.json"),
		`{"profiles":{"x":{"name":"Gemeinsam","lastVersionId":"26.2"},"y":{"name":"Nur alt","lastVersionId":"1.21"}}}`)
	schreibe(t, filepath.Join(mc, "launcher_profiles_microsoft_store.json"),
		`{"profiles":{"x":{"name":"Gemeinsam","lastVersionId":"26.2"},"z":{"name":"Nur Store","lastVersionId":"1.20"}}}`)
	e := Erkennen(o)[0]
	if len(e.Profile) != 3 {
		t.Fatalf("%d Profile: %+v", len(e.Profile), e.Profile)
	}
	profilMit(t, e, "x")
	profilMit(t, e, "y")
	profilMit(t, e, "store:z")

	// Nur die Store-Datei vorhanden.
	if err := os.Remove(filepath.Join(mc, "launcher_profiles.json")); err != nil {
		t.Fatal(err)
	}
	e = Erkennen(o)[0]
	if !e.Gefunden || len(e.Profile) != 2 {
		t.Errorf("nur Store: %+v", e)
	}
}

func TestSichereID(t *testing.T) {
	for id, ok := range map[string]bool{
		"26.2": true, "fabric-loader-0.20.1-26.2": true, "mein Eigenbau": true,
		"": false, ".": false, "..": false, `..\x`: false, "a/b": false, `a\b`: false, "C:x": false, "a..b": false,
	} {
		if sichereID(id) != ok {
			t.Errorf("sichereID(%q) = %v", id, !ok)
		}
	}
}

func TestVersionAufloesen(t *testing.T) {
	mc := t.TempDir()
	v := func(id, inhalt string) {
		schreibe(t, filepath.Join(mc, "versions", id, id+".json"), inhalt)
	}
	v("neo-21", `{"id":"neo-21","inheritsFrom":"1.21.1","libraries":[{"name":"net.neoforged:neoforge:21.1.5"}]}`)
	v("quilt-x", `{"id":"quilt-x","inheritsFrom":"1.21","libraries":[{"name":"org.quiltmc:quilt-loader:0.26.0"}]}`)
	v("eigenbau", `{"id":"eigenbau","inheritsFrom":"1.20.4"}`)
	v("1.21.4", `{"id":"1.21.4"}`)
	v("26w10a", `{"id":"26w10a"}`)
	v("umbenannt", `{"id":"1.19.2"}`)
	v("fabric-nur-name", `{"id":"fabric-nur-name","inheritsFrom":"1.21.4","libraries":[{"name":"net.fabricmc:fabric-loader:0.16.10"}]}`)
	v("neoforge-21.1.5", `{"id":"neoforge-21.1.5","inheritsFrom":"1.21.1"}`)
	for id, want := range map[string][2]string{
		"neo-21":                         {"1.21.1", LoaderNeoForge},
		"quilt-x":                        {"1.21", LoaderQuilt},
		"eigenbau":                       {"1.20.4", ""},
		"1.21.4":                         {"1.21.4", LoaderVanilla},
		"26w10a":                         {"26w10a", LoaderVanilla},
		"umbenannt":                      {"1.19.2", LoaderVanilla},
		"fabric-nur-name":                {"1.21.4", LoaderFabric},
		"neoforge-21.1.5":                {"1.21.1", LoaderNeoForge},
		"fabric-loader-0.20.1-26.2":      {"26.2", LoaderFabric}, // ohne Datei, aus dem Namen
		"fabric-loader-0.20.1-1.21-pre1": {"1.21-pre1", LoaderFabric},
		"quilt-loader-0.26.0-1.21.1":     {"1.21.1", LoaderQuilt},
		"1.20.1-forge-47.2.0":            {"1.20.1", LoaderForge}, // ohne Datei, aus dem Namen
		"25.9":                           {"25.9", LoaderVanilla}, // ohne Datei
		"irgendwas":                      {"", ""},
		"":                               {"", ""},
		"../x":                           {"", ""},
	} {
		mcv, l := versionAufloesen(mc, id)
		if mcv != want[0] || l != want[1] {
			t.Errorf("versionAufloesen(%q) = %q, %q; erwartet %q, %q", id, mcv, l, want[0], want[1])
		}
	}
}
