package launcherprofile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const labyToken = "GEHEIM-LABY-TOKEN-0815"

// labyFixture ist der Aufbau von %APPDATA%\LabyMod (anonymisiert).
func labyFixture(t *testing.T, o Opts) string {
	t.Helper()
	dir := filepath.Join(o.AppData, "LabyMod")
	game := strings.ReplaceAll(filepath.Join(dir, "instances", "uid-fabric", "game"), `\`, `\\`)
	schreibe(t, filepath.Join(dir, "instances.json"), `{
  "formatVersion": 1,
  "instances": [
    {"uid": "uid-default", "name": "Default", "createdAt": 1,
     "components": [{"uid": "net.minecraft", "version": "latest-release"}],
     "type": "labymod", "isDefault": true, "separateGameDirectory": false, "loaderTransformVersion": 6},
    {"uid": "uid-fabric", "name": "26.2 LabyMod", "createdAt": 2,
     "components": [{"uid": "net.minecraft", "version": "26.2"}],
     "type": "labymod", "labyModLoader": "fabric", "separateGameDirectory": true,
     "gameDirectory": "`+game+`",
     "analytics": {"launchCount": 1, "sessions": [{"startTime": 1}], "topServers": []}},
    {"uid": "uid-alt", "name": "Alt", "components": [{"uid": "net.minecraft", "version": "1.21.4"}],
     "type": "labymod", "labyModLoader": "fabric", "separateGameDirectory": true, "gameDirectory": "D:\\Laby Spiele\\alt"},
    {"uid": "uid-forge", "name": "Forge 26.2", "components": [{"uid": "net.minecraft", "version": "26.2"}],
     "type": "labymod", "labyModLoader": "forge", "separateGameDirectory": true, "gameDirectory": "D:\\Laby Spiele\\forge"},
    {"uid": "uid-geteilt", "name": "Geteilt 26.2", "components": [{"uid": "net.minecraft", "version": "26.2"}],
     "type": "labymod", "labyModLoader": "fabric", "separateGameDirectory": false},
    {"uid": "uid-ohnedir", "name": "Ohne Spielordner", "components": [{"uid": "net.minecraft", "version": "26.2"}],
     "type": "labymod", "labyModLoader": "fabric", "separateGameDirectory": true},
    {"uid": "uid-ohneversion", "name": "Ohne Version", "type": "labymod", "labyModLoader": "fabric", "separateGameDirectory": true, "gameDirectory": "D:\\x"},
    {"uid": "", "name": "Ohne UID"}
  ],
  "groups": [],
  "selectedInstanceUid": "uid-fabric"
}`)
	schreibe(t, filepath.Join(dir, "launcher-meta.json"), `{"defaultVersion":"26.2","defaultReleaseChannel":"production"}`)
	schreibe(t, filepath.Join(dir, "launcher-tokens.json"), `{"accessToken":"`+labyToken+`"}`)
	return dir
}

func TestLabyProfile(t *testing.T) {
	o := testOpts(t)
	dir := labyFixture(t, o)
	mc := filepath.Join(o.AppData, ".minecraft")
	e := Erkennen(o)[2]

	if !e.Gefunden || e.Hinweis != "" || len(e.Profile) != 7 {
		t.Fatalf("Gefunden=%v Hinweis=%q Profile=%d", e.Gefunden, e.Hinweis, len(e.Profile))
	}

	// Separate Fabric-Instanz: Pfad aus gameDirectory, bestätigt (kein Hinweis).
	p := profilMit(t, e, "uid-fabric")
	erwarte(t, p, true, "")
	want := filepath.Join(dir, "instances", "uid-fabric", "game", "labymod-neo", "fabric", "26.2", "mods")
	if p.ModsOrdner != want || p.Geteilt || p.Loader != LoaderFabric || p.MCVersion != "26.2" || p.Hinweis != "" || p.Launcher != Laby || p.Name != "26.2 LabyMod" {
		t.Errorf("uid-fabric: %+v, erwartet Mods %q", p, want)
	}

	// Standardinstanz: latest-release bleibt unaufgelöst, kein Loader, kein Mods-Ordner.
	p = profilMit(t, e, "uid-default")
	erwarte(t, p, false, "Loader unbekannt, Version unbekannt (latest-release)")
	if p.MCVersion != "" || p.Loader != "" || p.ModsOrdner != "" || !p.Geteilt {
		t.Errorf("uid-default: %+v", p)
	}
	if !strings.Contains(p.Hinweis, "latest-release ist nicht aufgelöst") ||
		!strings.Contains(p.Hinweis, "defaultVersion 26.2 (unbestätigt, nicht übernommen)") {
		t.Errorf("uid-default Hinweis: %q", p.Hinweis)
	}

	erwarte(t, profilMit(t, e, "uid-alt"), false, "Minecraft 1.21.4 statt 26.2")
	p = profilMit(t, e, "uid-forge")
	erwarte(t, p, false, "Loader: Forge")
	if p.ModsOrdner != filepath.Join(`D:\Laby Spiele\forge`, "labymod-neo", "forge", "26.2", "mods") {
		t.Errorf("uid-forge: %+v", p)
	}

	// Geteilte Instanz mit Fabric und fester Version: Ordner aus .minecraft abgeleitet, als unbestätigt gekennzeichnet.
	p = profilMit(t, e, "uid-geteilt")
	erwarte(t, p, true, "")
	if !p.Geteilt || p.ModsOrdner != filepath.Join(mc, "labymod-neo", "fabric", "26.2", "mods") ||
		!strings.Contains(p.Hinweis, "unbestätigt") {
		t.Errorf("uid-geteilt: %+v", p)
	}

	// Separat ohne gameDirectory: Muster instances\<uid>\game, unbestätigt.
	p = profilMit(t, e, "uid-ohnedir")
	if p.ModsOrdner != filepath.Join(dir, "instances", "uid-ohnedir", "game", "labymod-neo", "fabric", "26.2", "mods") ||
		!strings.Contains(p.Hinweis, "unbestätigt") {
		t.Errorf("uid-ohnedir: %+v", p)
	}

	// Ohne Komponentenliste: Version unbekannt, kein Mods-Ordner.
	p = profilMit(t, e, "uid-ohneversion")
	erwarte(t, p, false, "Version unbekannt")
	if p.ModsOrdner != "" || !strings.Contains(p.Hinweis, "nicht bestimmbar") {
		t.Errorf("uid-ohneversion: %+v", p)
	}

	// Eintrag ohne UID wird übergangen; keine Zugangsdaten im Ergebnis.
	for _, p := range e.Profile {
		if p.ID == "" {
			t.Errorf("Profil ohne ID: %+v", p)
		}
	}
	keinGeheimnis(t, Erkennen(o), labyToken)
}

// Ohne launcher-meta.json bleibt latest-release ohne Zusatz.
func TestLabyOhneMeta(t *testing.T) {
	o := testOpts(t)
	dir := labyFixture(t, o)
	if err := os.Remove(filepath.Join(dir, "launcher-meta.json")); err != nil {
		t.Fatal(err)
	}
	p := profilMit(t, Erkennen(o)[2], "uid-default")
	if p.Hinweis != "latest-release ist nicht aufgelöst; Mods-Ordner nicht bestimmbar (Loader oder Version unbekannt)" {
		t.Errorf("Hinweis: %q", p.Hinweis)
	}
}

func TestLabyKaputtUndFehlend(t *testing.T) {
	o := testOpts(t)
	e := Erkennen(o)[2]
	if e.Gefunden || e.Hinweis != "Laby Client nicht gefunden" {
		t.Errorf("ohne Ordner: %+v", e)
	}

	// Ordner da, instances.json fehlt.
	dir := filepath.Join(o.AppData, "LabyMod")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e = Erkennen(o)[2]
	if !e.Gefunden || len(e.Profile) != 0 || !strings.Contains(e.Hinweis, "einmal starten") {
		t.Errorf("ohne instances.json: %+v", e)
	}

	// Nur die Installation (LocalAppData) ist da.
	o2 := testOpts(t)
	if err := os.MkdirAll(filepath.Join(o2.LocalAppData, "Programs", "LabyModLauncher"), 0o755); err != nil {
		t.Fatal(err)
	}
	if e := Erkennen(o2)[2]; !e.Gefunden {
		t.Errorf("Installation ohne Daten: %+v", e)
	}

	for name, inhalt := range map[string]string{
		"kaputt":      `{"instances": [`,
		"muell":       "\x00\xff\x00",
		"leer":        "",
		"falscheForm": `{"instances": "x"}`,
		"liste":       `[]`,
	} {
		schreibe(t, filepath.Join(dir, "instances.json"), inhalt)
		e = Erkennen(o)[2]
		if !e.Gefunden || len(e.Profile) != 0 || e.Hinweis == "" {
			t.Errorf("%s: %+v", name, e)
		}
	}
	if h := Erkennen(o)[2].Hinweis; strings.Contains(h, o.AppData) {
		t.Errorf("Hinweis enthält den Pfad: %q", h)
	}

	// Gültig, aber keine Instanzen.
	schreibe(t, filepath.Join(dir, "instances.json"), `{"formatVersion":1,"instances":[]}`)
	e = Erkennen(o)[2]
	if !e.Gefunden || len(e.Profile) != 0 || e.Hinweis != "keine Instanzen" {
		t.Errorf("leere Liste: %+v", e)
	}

	// Kaputte Meta-Datei schadet nicht; ungültige defaultVersion wird nicht gezeigt.
	schreibe(t, filepath.Join(dir, "instances.json"),
		`{"instances":[{"uid":"d","name":"D","components":[{"uid":"net.minecraft","version":"latest-release"}],"separateGameDirectory":false}]}`)
	for _, meta := range []string{`{kaputt`, `{"defaultVersion":"<script>"}`} {
		schreibe(t, filepath.Join(dir, "launcher-meta.json"), meta)
		p := profilMit(t, Erkennen(o)[2], "d")
		if strings.Contains(p.Hinweis, "defaultVersion") {
			t.Errorf("meta %q: Hinweis %q", meta, p.Hinweis)
		}
	}
}
