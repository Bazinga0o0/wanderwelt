package app

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

// zaehleLauncher ersetzt das Öffnen des Launchers und zählt die Aufrufe.
func zaehleLauncher(t *testing.T, err error) *int {
	t.Helper()
	n := new(int)
	old := openLauncherFn
	openLauncherFn = func() error { *n++; return err }
	t.Cleanup(func() { openLauncherFn = old })
	return n
}

// Ohne Datei ist „Minecraft-Launcher beim Klick öffnen“ an (Standard);
// Umlegen wird je PC gespeichert (im Home, nicht in der Gruppe) und überlebt
// einen Neustart; Wiederanschalten stellt den Standard wieder her.
func TestLauncherEinstellungStandardLesenSpeichern(t *testing.T) {
	t.Setenv("WANDERWELT_HOME", t.TempDir())
	if !launcherOeffnenAn() {
		t.Fatal("ohne Datei nicht an")
	}
	if err := setLauncherOeffnen(false); err != nil {
		t.Fatal(err)
	}
	if launcherOeffnenAn() {
		t.Fatal("nach „aus“ noch an")
	}
	if want := filepath.Join(group.Home(), pcDatei); pcPfad() != want {
		t.Errorf("Datei %s, erwartet %s (je PC, nicht je Gruppe)", pcPfad(), want)
	}
	if _, err := os.Stat(pcPfad()); err != nil {
		t.Errorf("Datei fehlt: %v", err)
	}
	if err := setLauncherOeffnen(true); err != nil {
		t.Fatal(err)
	}
	if !launcherOeffnenAn() {
		t.Fatal("nach „an“ nicht an")
	}
}

// Eine unlesbare Datei gilt als Standard (an); Speichern ersetzt sie.
func TestLauncherEinstellungVerdorbeneDatei(t *testing.T) {
	t.Setenv("WANDERWELT_HOME", t.TempDir())
	if err := os.WriteFile(pcPfad(), []byte("{kaputt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !launcherOeffnenAn() {
		t.Fatal("verdorbene Datei: nicht an")
	}
	if err := setLauncherOeffnen(false); err != nil {
		t.Fatal(err)
	}
	if launcherOeffnenAn() {
		t.Fatal("nach „aus“ noch an")
	}
}

// An: openLauncher öffnet den Launcher. Aus: nirgends, mit einem Hinweis
// ohne „bitte selbst starten“, der das Profil nennt.
func TestOpenLauncherBeachtetEinstellung(t *testing.T) {
	t.Setenv("WANDERWELT_HOME", t.TempDir())
	n := zaehleLauncher(t, nil)
	if got := openLauncher(); got != launcherHint || *n != 1 {
		t.Fatalf("an: %q, %d Aufrufe", got, *n)
	}
	if err := setLauncherOeffnen(false); err != nil {
		t.Fatal(err)
	}
	got := openLauncher()
	if *n != 1 {
		t.Fatalf("aus: Launcher %d-mal geöffnet", *n)
	}
	if got != launcherHintAus || !strings.Contains(got, "Öffne den Minecraft-Launcher und wähle das Profil wanderwelt.") ||
		strings.Contains(got, "selbst starten") || !strings.Contains(got, "einmal neu") {
		t.Fatalf("aus: Hinweis %q", got)
	}
}

// Alle Stellen, die den Launcher öffnen (Server bereit, „Du hostest
// gerade“), gehen über openLauncher und achten die Einstellung.
func TestLauncherAusNirgendsGeoeffnet(t *testing.T) {
	t.Setenv("WANDERWELT_HOME", t.TempDir())
	t.Setenv("WANDERWELT_MINECRAFT_DIR", t.TempDir())
	n := zaehleLauncher(t, nil)
	if err := setLauncherOeffnen(false); err != nil {
		t.Fatal(err)
	}
	notes := countNotify(t)

	a := &App{ctx: t.Context(), hostCancel: func() {}}
	a.serverReady("mc.example.org:15565", "26.2", false, nil)
	waitFor(t, "Hinweis", func() bool { return len(notes()) == 1 })
	if n1 := notes()[0]; !strings.Contains(n1, launcherHintAus) {
		t.Errorf("Server bereit: %q", n1)
	}

	// „Hosten starten“ auf dem PC, der schon hostet.
	a = &App{ctx: t.Context(), hostCancel: func() {}, hostAddr: "mc.example.org:15565"}
	a.startPlay(0)
	waitFor(t, "zweiter Hinweis", func() bool { return len(notes()) == 2 })
	if n2 := notes()[1]; !strings.Contains(n2, "Du hostest gerade") || !strings.Contains(n2, launcherHintAus) {
		t.Errorf("Du hostest gerade: %q", n2)
	}
	if *n != 0 {
		t.Fatalf("Launcher %d-mal geöffnet, obwohl aus", *n)
	}
}

// In der Testumgebung bleibt es bei „bitte selbst starten“, solange die
// Einstellung an ist (bisheriges Verhalten).
func TestOpenLauncherAnTestumgebungUnveraendert(t *testing.T) {
	t.Setenv("WANDERWELT_HOME", t.TempDir())
	t.Setenv("WANDERWELT_MINECRAFT_DIR", t.TempDir())
	if got := openLauncher(); !strings.HasSuffix(got, " Minecraft-Launcher bitte selbst starten.") {
		t.Fatalf("Hinweis %q", got)
	}
}

// Das Fenster schaltet die Einstellung über POST /v1/launcher und liest sie
// aus dem Zustand zurück (Standard: nicht aus).
func TestFensterLauncherSchalter(t *testing.T) {
	probeAnzeige(t)
	ft := startFenster(t, nil)
	holeZustand := func() fensterapi.Zustand {
		t.Helper()
		code, body := ft.mit(t, "GET", "/v1/zustand", "")
		if code != http.StatusOK {
			t.Fatalf("zustand: %d %q", code, body)
		}
		var z fensterapi.Zustand
		if err := json.Unmarshal([]byte(body), &z); err != nil {
			t.Fatal(err)
		}
		return z
	}
	if z := holeZustand(); z.LauncherAus {
		t.Fatal("Standard: Launcher öffnen ist an")
	}
	if code, body := ft.mit(t, "POST", "/v1/launcher", `{"an":false}`); code != http.StatusOK || !strings.Contains(body, `"an":false`) {
		t.Fatalf("launcher aus: %d %q", code, body)
	}
	if z := holeZustand(); !z.LauncherAus {
		t.Fatal("nach „aus“ zeigt der Zustand sie an")
	}
	if launcherOeffnenAn() {
		t.Fatal("Datei nicht geschrieben")
	}
	if code, _ := ft.mit(t, "POST", "/v1/launcher", `{"an":true}`); code != http.StatusOK {
		t.Fatalf("launcher an: %d", code)
	}
	if z := holeZustand(); z.LauncherAus {
		t.Fatal("nach „an“ zeigt der Zustand sie aus")
	}
	if code, _ := ft.mit(t, "POST", "/v1/launcher", `kaputt`); code != http.StatusBadRequest {
		t.Fatalf("kaputter Körper: %d, erwartet 400", code)
	}
	if code, _, _ := ft.roh(t, "POST", "/v1/launcher", ft.host, "", `{"an":false}`); code != http.StatusForbidden {
		t.Fatalf("ohne Token: %d, erwartet 403", code)
	}
	if !launcherOeffnenAn() {
		t.Fatal("Anfrage ohne Token hat die Einstellung geändert")
	}
}

// Das Tray-Menü „Hosten starten“ bzw. „Mitspielen“ folgt dem Status; die
// Sperre bei laufender Aktion bleibt wie bisher.
func TestTrayPlayEintrag(t *testing.T) {
	host := &api.Status{Host: &api.HostInfo{MinecraftName: "Mara"}}
	cases := []struct {
		name    string
		st      *api.Status
		busy    string
		hosting bool
		want    string
		enabled bool
	}{
		{"Status unbekannt", nil, "", false, "Hosten starten", true},
		{"niemand hostet", &api.Status{}, "", false, "Hosten starten", true},
		{"niemand hostet, Aktion läuft", &api.Status{}, "Welt übernehmen", false, "Hosten starten", false},
		{"jemand hostet", host, "", false, "Mitspielen", true},
		{"jemand hostet, Aktion läuft", host, "Welt übernehmen", false, "Mitspielen", false},
		{"dieser PC hostet", host, "Spielen", true, "Mitspielen", true},
		{"Bewerbung nach Wartung", &api.Status{}, fortLabel, false, "Hosten starten", true},
	}
	for _, c := range cases {
		label, _, enabled := trayPlayEintrag(c.st, c.busy, c.hosting)
		if label != c.want || enabled != c.enabled {
			t.Errorf("%s: %q enabled=%v, erwartet %q enabled=%v", c.name, label, enabled, c.want, c.enabled)
		}
	}
}
