package app

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/deps"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/launcherprofile"
)

// clientAttrappe ersetzt Erkennung, Fabric-Installation und Launcher-Profil
// (nie echte Launcher, nie echtes Netz) und zählt die Aufrufe.
type clientAttrappe struct {
	mu       sync.Mutex
	erkannt  []launcherprofile.Erkannt
	erkennen int
	panik    bool

	installiert     []string // Versionen, für die InstallFabric lief
	installFehl     error
	installWart     chan struct{} // wenn gesetzt: InstallFabric wartet darauf
	installBegonnen chan struct{}
	profilFuer      []string
	profilFehl      error
}

func (c *clientAttrappe) zaehler() (erkennen int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.erkennen
}

func (c *clientAttrappe) setze(erk ...launcherprofile.Erkannt) {
	c.mu.Lock()
	c.erkannt = erk
	c.mu.Unlock()
}

func ersetzeClient(t *testing.T, erk ...launcherprofile.Erkannt) *clientAttrappe {
	t.Helper()
	c := &clientAttrappe{erkannt: erk}
	oe, oo, oi, op := erkenneClientFn, clientOptsFn, installFabricFn, ensureProfilFn
	t.Cleanup(func() { erkenneClientFn, clientOptsFn, installFabricFn, ensureProfilFn = oe, oo, oi, op })
	erkenneClientFn = func(launcherprofile.Opts) []launcherprofile.Erkannt {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.erkennen++
		if c.panik {
			panic("kaputt")
		}
		return append([]launcherprofile.Erkannt(nil), c.erkannt...)
	}
	clientOptsFn = func() launcherprofile.Opts { return launcherprofile.Opts{} }
	installFabricFn = func(ctx context.Context, mc string) (deps.FabricInstalliert, error) {
		c.mu.Lock()
		c.installiert = append(c.installiert, mc)
		wart, begonnen, fehl := c.installWart, c.installBegonnen, c.installFehl
		c.mu.Unlock()
		if begonnen != nil {
			close(begonnen)
		}
		if wart != nil {
			<-wart
		}
		if fehl != nil {
			return deps.FabricInstalliert{}, fehl
		}
		return deps.FabricInstalliert{ID: "fabric-loader-0.20.1-" + mc, Loader: "0.20.1", Neu: true}, nil
	}
	ensureProfilFn = func(mc string) error {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.profilFuer = append(c.profilFuer, mc)
		return c.profilFehl
	}
	return c
}

func stdProfil(id, name string, ok bool) launcherprofile.Profil {
	p := launcherprofile.Profil{Launcher: launcherprofile.Standard, ID: id, Name: name, MCVersion: "26.2", Loader: "fabric",
		ModsOrdner: filepath.Join(`C:\mc`, id, "mods"), Kompatibel: ok}
	if !ok {
		p.Loader, p.Grund = "vanilla", "Loader: Vanilla"
	}
	return p
}

func erkanntStd(profile ...launcherprofile.Profil) launcherprofile.Erkannt {
	return launcherprofile.Erkannt{Launcher: launcherprofile.Standard, Gefunden: true, Profile: profile}
}

func erkanntModrinth(profile ...launcherprofile.Profil) launcherprofile.Erkannt {
	for i := range profile {
		profile[i].Launcher = launcherprofile.Modrinth
	}
	return launcherprofile.Erkannt{Launcher: launcherprofile.Modrinth, Gefunden: true, Profile: profile}
}

func erkanntLeer(l launcherprofile.Launcher) launcherprofile.Erkannt {
	return launcherprofile.Erkannt{Launcher: l}
}

func (ft *fensterTest) zustandClient(t *testing.T) fensterapi.ClientWahl {
	t.Helper()
	code, body := ft.mit(t, "GET", "/v1/zustand", "")
	if code != http.StatusOK {
		t.Fatalf("zustand: %d %q", code, body)
	}
	var z fensterapi.Zustand
	if err := json.Unmarshal([]byte(body), &z); err != nil {
		t.Fatal(err)
	}
	return z.ClientWahl
}

// Die Launcher-Namen der Schnittstelle sind die des Pakets (die Wahl wird
// unter diesen Namen gespeichert).
func TestClientLauncherNamen(t *testing.T) {
	if string(launcherprofile.Standard) != fensterapi.LauncherStandard || string(launcherprofile.Modrinth) != fensterapi.LauncherModrinth ||
		string(launcherprofile.Laby) != fensterapi.LauncherLaby {
		t.Fatal("Launcher-Namen weichen ab")
	}
}

// Die Wahl liegt je PC in einstellungen.json (Home, nicht Gruppe), lässt die
// übrigen Einstellungen in Ruhe und überlebt einen Neustart; eine verdorbene
// Datei gilt als „nichts gewählt“ und wird beim Speichern ersetzt.
func TestClientWahlSpeichern(t *testing.T) {
	t.Setenv("WANDERWELT_HOME", t.TempDir())
	if g := clientGemerkt(); g != (clientGewaehlt{}) {
		t.Fatalf("ohne Datei: %+v", g)
	}
	if err := setLauncherOeffnen(false); err != nil {
		t.Fatal(err)
	}
	if err := setNeuigkeitenGesehen("0.1.11"); err != nil {
		t.Fatal(err)
	}
	w := clientGewaehlt{"modrinth", "inst-1", "Wanderwelt Fabric", `C:\Users\x\AppData\Roaming\ModrinthApp\profiles\w\mods`}
	if err := setClientGemerkt(w); err != nil {
		t.Fatal(err)
	}
	if g := clientGemerkt(); g != w {
		t.Fatalf("gelesen %+v", g)
	}
	if launcherOeffnenAn() || neuigkeitenGesehen() != "0.1.11" {
		t.Error("andere Einstellungen verändert")
	}
	raw, err := os.ReadFile(pcPfad())
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"client_launcher": "modrinth"`, `"client_profil": "inst-1"`, `"client_profil_name": "Wanderwelt Fabric"`, `"client_mods_ordner"`} {
		if !strings.Contains(string(raw), k) {
			t.Errorf("einstellungen.json ohne %s:\n%s", k, raw)
		}
	}
	// Andere Einstellungen lassen die Wahl in Ruhe.
	if err := setLauncherOeffnen(true); err != nil {
		t.Fatal(err)
	}
	if g := clientGemerkt(); g != w {
		t.Fatalf("Wahl nach anderer Einstellung: %+v", g)
	}
	// Aufheben.
	if err := setClientGemerkt(clientGewaehlt{}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(pcPfad()); strings.Contains(string(raw), "client_") {
		t.Errorf("Felder bleiben stehen:\n%s", raw)
	}
	// Verdorbene Datei.
	if err := os.WriteFile(pcPfad(), []byte("{kaputt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if g := clientGemerkt(); g != (clientGewaehlt{}) {
		t.Fatalf("verdorbene Datei: %+v", g)
	}
	if err := setClientGemerkt(w); err != nil {
		t.Fatal(err)
	}
	if g := clientGemerkt(); g != w {
		t.Fatalf("nach Ersetzen: %+v", g)
	}
}

// Name und Mods-Ordner werden nachgezogen, aber nur, wenn die Wahl noch
// dieselbe ist (nicht über eine inzwischen geänderte Wahl).
func TestClientNachziehen(t *testing.T) {
	t.Setenv("WANDERWELT_HOME", t.TempDir())
	alt := clientGewaehlt{"standard", "p1", "Alt", `C:\a\mods`}
	setClientGemerkt(alt)
	neu := clientGewaehlt{"standard", "p1", "Neu", `C:\b\mods`}
	if err := clientNachziehen(alt, neu); err != nil {
		t.Fatal(err)
	}
	if g := clientGemerkt(); g != neu {
		t.Fatalf("nachgezogen: %+v", g)
	}
	setClientGemerkt(clientGewaehlt{"standard", "p2", "Anderes", `C:\c\mods`})
	if err := clientNachziehen(alt, neu); err != nil {
		t.Fatal(err)
	}
	if g := clientGemerkt(); g.Profil != "p2" || g.Name != "Anderes" {
		t.Fatalf("geänderte Wahl überschrieben: %+v", g)
	}
}

// Prüfung der gespeicherten Wahl gegen die letzte Erkennung.
func TestBewerteClientWahl(t *testing.T) {
	std := fensterapi.ClientLauncher{Launcher: "standard", Gefunden: true, Profile: []fensterapi.ClientProfil{
		{ID: "gut", Name: "Gut", Kompatibel: true, ModsOrdner: `C:\mc\mods`},
		{ID: "alt", Name: "Alt", Kompatibel: false, Grund: "Minecraft 1.21 statt 26.2"},
	}}
	e := &fensterapi.ClientErkennung{Zielversion: "26.2", Launcher: []fensterapi.ClientLauncher{std, {Launcher: "laby"}}}
	cases := []struct {
		name     string
		w        clientGewaehlt
		e        *fensterapi.ClientErkennung
		pruefung string
		hinweis  string // Teilstring
	}{
		{"nichts gewählt", clientGewaehlt{}, e, "", ""},
		{"nichts gewählt, keine Erkennung", clientGewaehlt{}, nil, "", ""},
		{"nur Launcher", clientGewaehlt{Launcher: "standard"}, e, "", ""},
		{"nur Launcher, keine Erkennung", clientGewaehlt{Launcher: "standard"}, nil, "", ""},
		{"Profil, keine Erkennung", clientGewaehlt{"standard", "gut", "Gut", `C:\x`}, nil, "ungeprueft", ""},
		{"ok", clientGewaehlt{"standard", "gut", "Gut (alt)", `C:\x`}, e, "ok", ""},
		{"Profil weg", clientGewaehlt{"standard", "weg", "Weg", `C:\x`}, e, "fehlt", "Das gewählte Profil „Weg“ gibt es nicht mehr"},
		{"Profil weg, ohne Namen", clientGewaehlt{"standard", "weg", "", ""}, e, "fehlt", "„weg“"},
		{"nicht mehr kompatibel", clientGewaehlt{"standard", "alt", "Alt", ``}, e, "inkompatibel", "nicht mehr kompatibel: Minecraft 1.21 statt 26.2"},
		{"Launcher nicht gefunden", clientGewaehlt{"laby", "x", "X", ``}, e, "fehlt", "Laby Client ist auf diesem PC nicht mehr zu finden"},
		{"Launcher unbekannt in der Erkennung", clientGewaehlt{"modrinth", "x", "X", ``}, e, "fehlt", "Modrinth App"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := bewerteClientWahl(c.w, c.e)
			if got.Pruefung != c.pruefung || !strings.Contains(got.Hinweis, c.hinweis) || (c.pruefung != "" && c.pruefung != "ok" && c.pruefung != "ungeprueft" && got.Hinweis == "") {
				t.Errorf("Pruefung %q Hinweis %q, erwartet %q / …%s…", got.Pruefung, got.Hinweis, c.pruefung, c.hinweis)
			}
			if got.Launcher != c.w.Launcher || got.ProfilID != c.w.Profil {
				t.Errorf("Wahl nicht durchgereicht: %+v", got)
			}
		})
	}
	// Bei „ok“ gelten Name und Mods-Ordner der Erkennung.
	got := bewerteClientWahl(clientGewaehlt{"standard", "gut", "Gut (alt)", `C:\x`}, e)
	if got.ProfilName != "Gut" || got.ModsOrdner != `C:\mc\mods` {
		t.Errorf("Name/Ordner: %+v", got)
	}
}

// Alle neuen Endpunkte verlangen das Token und den Host-Kopf; ohne beides
// passiert nichts.
func TestClientEndpunkteToken(t *testing.T) {
	probeAnzeige(t)
	c := ersetzeClient(t, erkanntStd(stdProfil("p", "Wanderwelt", true)))
	ft := startFenster(t, nil)
	endpoints := []struct{ method, path, body string }{
		{"GET", "/v1/clientprofile", ""},
		{"GET", "/v1/clientprofile?neu=1", ""},
		{"POST", "/v1/clientwahl", `{"launcher":"standard","profil":"p"}`},
		{"POST", "/v1/fabricinstall", ""},
		{"POST", "/v1/clientordner", ""},
	}
	port := strings.TrimPrefix(ft.host, "127.0.0.1:")
	cases := []struct{ name, host, auth string }{
		{"ohne Token", ft.host, ""},
		{"falsches Token", ft.host, "Bearer " + strings.Repeat("0", len(ft.token))},
		{"Token ohne Bearer", ft.host, ft.token},
		{"Host localhost", "localhost:" + port, "Bearer " + ft.token},
		{"Host anderer Port", "127.0.0.1:1", "Bearer " + ft.token},
	}
	for _, ep := range endpoints {
		for _, tc := range cases {
			if code, _, body := ft.roh(t, ep.method, ep.path, tc.host, tc.auth, ep.body); code != http.StatusForbidden {
				t.Errorf("%s %s, %s: %d %q, erwartet 403", ep.method, ep.path, tc.name, code, body)
			}
		}
	}
	if g := clientGemerkt(); g != (clientGewaehlt{}) {
		t.Errorf("Wahl ohne Token gespeichert: %+v", g)
	}
	if n := c.zaehler(); n != 0 || len(c.installiert) != 0 {
		t.Errorf("ohne Token: %d Erkennungen, Installation %v", n, c.installiert)
	}
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if len(ft.opened) != 0 {
		t.Errorf("Ordner ohne Token geöffnet: %v", ft.opened)
	}
}

// GET /v1/clientprofile: kurz gemerkt, mit neu=1 frisch; die Antwort trägt
// die Profile samt Kompatibilität.
func TestClientProfileAnsicht(t *testing.T) {
	probeAnzeige(t)
	c := ersetzeClient(t,
		erkanntStd(stdProfil("p1", "Wanderwelt", true), stdProfil("p2", "Vanilla", false)),
		erkanntModrinth(),
		erkanntLeer(launcherprofile.Laby))
	ft := startFenster(t, nil)
	hole := func(pfad string) fensterapi.ClientErkennung {
		t.Helper()
		code, body := ft.mit(t, "GET", pfad, "")
		if code != http.StatusOK {
			t.Fatalf("%s: %d %q", pfad, code, body)
		}
		var e fensterapi.ClientErkennung
		if err := json.Unmarshal([]byte(body), &e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	e := hole("/v1/clientprofile")
	if e.Zielversion != "26.2" || len(e.Launcher) != 3 || e.Launcher[0].Launcher != "standard" || e.Launcher[2].Gefunden {
		t.Fatalf("Erkennung %+v", e)
	}
	ps := e.Launcher[0].Profile
	if len(ps) != 2 || !ps[0].Kompatibel || ps[1].Kompatibel || ps[1].Grund != "Loader: Vanilla" || ps[0].ModsOrdner == "" {
		t.Fatalf("Profile %+v", ps)
	}
	hole("/v1/clientprofile")
	if n := c.zaehler(); n != 1 {
		t.Fatalf("gemerkt: %d Erkennungen, erwartet 1", n)
	}
	// Das Profil verschwindet im Launcher; erst „neu“ sieht es.
	c.setze(erkanntStd(stdProfil("p2", "Vanilla", false)), erkanntModrinth(), erkanntLeer(launcherprofile.Laby))
	if e := hole("/v1/clientprofile"); len(e.Launcher[0].Profile) != 2 {
		t.Error("ohne neu: schon frisch gelesen")
	}
	if e := hole("/v1/clientprofile?neu=1"); len(e.Launcher[0].Profile) != 1 || c.zaehler() != 2 {
		t.Errorf("neu=1: %+v, %d Erkennungen", e.Launcher[0].Profile, c.zaehler())
	}
}

// Ein Absturz der Erkennung bleibt ein Hinweis: die Instanz läuft weiter.
func TestClientErkennungPanik(t *testing.T) {
	probeAnzeige(t)
	c := ersetzeClient(t)
	c.panik = true
	ft := startFenster(t, nil)
	code, body := ft.mit(t, "GET", "/v1/clientprofile?neu=1", "")
	if code != http.StatusOK {
		t.Fatalf("%d %q", code, body)
	}
	var e fensterapi.ClientErkennung
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		t.Fatal(err)
	}
	if len(e.Launcher) != 3 || e.Launcher[0].Gefunden || e.Launcher[0].Hinweis == "" {
		t.Fatalf("Erkennung nach Panik: %+v", e)
	}
	if code, _ := ft.mit(t, "GET", "/v1/zustand", ""); code != http.StatusOK {
		t.Fatalf("zustand danach: %d", code)
	}
}

// POST /v1/clientwahl: nur Gefundenes und Kompatibles lässt sich wählen,
// ungültige Eingaben werden abgelehnt, ohne zu speichern; der Zustand zeigt
// die Wahl.
func TestClientWahlAktion(t *testing.T) {
	probeAnzeige(t)
	ersetzeClient(t,
		erkanntStd(stdProfil("gut", "Wanderwelt", true), stdProfil("alt", "Vanilla", false)),
		erkanntModrinth(launcherprofile.Profil{ID: "m1", Name: "Fabric 26.2", MCVersion: "26.2", Loader: "fabric", Kompatibel: true, ModsOrdner: `C:\m\mods`}),
		erkanntLeer(launcherprofile.Laby))
	ft := startFenster(t, nil)
	senden := func(body string) (int, string) { return ft.mit(t, "POST", "/v1/clientwahl", body) }

	// Was nicht geht: nichts wird gespeichert.
	abgelehnt := []struct {
		name, body string
		code       int
		text       string
	}{
		{"kein JSON", `kaputt`, 400, "Erwartet"},
		{"unbekanntes Feld", `{"launcher":"standard","profil":"gut","pfad":"C:\\x"}`, 400, "Erwartet"},
		{"Profil ohne Launcher", `{"profil":"gut"}`, 400, "kennt wanderwelt nicht"},
		{"unbekannter Launcher", `{"launcher":"curseforge"}`, 400, "kennt wanderwelt nicht"},
		{"Launcher mit Pfadzeichen", `{"launcher":"../standard"}`, 400, "kennt wanderwelt nicht"},
		{"Steuerzeichen in der ID", `{"launcher":"standard","profil":"a\u0000b"}`, 400, "gibt es nicht"},
		{"zu lange ID", `{"launcher":"standard","profil":"` + strings.Repeat("x", maxProfilID+1) + `"}`, 400, "gibt es nicht"},
		{"Launcher nicht gefunden", `{"launcher":"laby"}`, 409, "nicht gefunden"},
		{"Profil unbekannt", `{"launcher":"standard","profil":"weg"}`, 409, "gibt es nicht (mehr)"},
		{"Profil eines anderen Launchers", `{"launcher":"standard","profil":"m1"}`, 409, "gibt es nicht (mehr)"},
		{"nicht kompatibel", `{"launcher":"standard","profil":"alt"}`, 409, "Loader: Vanilla"},
	}
	for _, c := range abgelehnt {
		code, body := senden(c.body)
		if code != c.code || !strings.Contains(fehlerText(t, body), c.text) {
			t.Errorf("%s: %d %q, erwartet %d …%s…", c.name, code, body, c.code, c.text)
		}
	}
	if g := clientGemerkt(); g != (clientGewaehlt{}) {
		t.Fatalf("Abgelehntes gespeichert: %+v", g)
	}

	// Nur der Launcher.
	if code, body := senden(`{"launcher":"modrinth"}`); code != http.StatusOK {
		t.Fatalf("Launcher: %d %q", code, body)
	}
	if g := clientGemerkt(); g != (clientGewaehlt{Launcher: "modrinth"}) {
		t.Fatalf("Launcher gespeichert: %+v", g)
	}
	// Profil des gewählten Launchers.
	if code, body := senden(`{"launcher":"standard","profil":"gut"}`); code != http.StatusOK {
		t.Fatalf("Profil: %d %q", code, body)
	}
	g := clientGemerkt()
	if g.Launcher != "standard" || g.Profil != "gut" || g.Name != "Wanderwelt" || g.Mods != stdProfil("gut", "", true).ModsOrdner {
		t.Fatalf("gespeichert: %+v", g)
	}
	w := ft.zustandClient(t)
	if w.Launcher != "standard" || w.ProfilID != "gut" || w.Pruefung != "ok" || w.ProfilName != "Wanderwelt" || w.Hinweis != "" {
		t.Fatalf("Zustand: %+v", w)
	}
	// Wechsel zu Modrinth.
	if code, body := senden(`{"launcher":"modrinth","profil":"m1"}`); code != http.StatusOK || !strings.Contains(body, `"ModsOrdner":"C:\\m\\mods"`) {
		t.Fatalf("Modrinth: %d %q", code, body)
	}
	// Aufheben.
	if code, _ := senden(`{}`); code != http.StatusOK {
		t.Fatalf("aufheben: %d", code)
	}
	if g := clientGemerkt(); g != (clientGewaehlt{}) {
		t.Fatalf("nach Aufheben: %+v", g)
	}
	if w := ft.zustandClient(t); w.Launcher != "" || w.Pruefung != "" {
		t.Fatalf("Zustand nach Aufheben: %+v", w)
	}
}

// Beim Start (und beim Öffnen des Reiters) wird die gespeicherte Wahl
// geprüft: ein verschwundenes oder nicht mehr kompatibles Profil führt zu
// einem Hinweis im Zustand, nicht zu einem Absturz; ohne Wahl wird beim Start
// nichts gelesen.
func TestClientWahlPruefungBeimStart(t *testing.T) {
	probeAnzeige(t)
	c := ersetzeClient(t, erkanntStd(stdProfil("gut", "Wanderwelt", true)), erkanntModrinth(), erkanntLeer(launcherprofile.Laby))
	ft := startFenster(t, nil)

	// Ohne Wahl: der Start liest keine Launcher.
	ft.a.clientStart()
	if n := c.zaehler(); n != 0 {
		t.Fatalf("Start ohne Wahl: %d Erkennungen", n)
	}
	if w := ft.zustandClient(t); w.Pruefung != "" {
		t.Fatalf("ohne Wahl: %+v", w)
	}

	// Mit Wahl: vor der Prüfung „ungeprueft“, danach „ok“.
	setClientGemerkt(clientGewaehlt{"standard", "gut", "Wanderwelt", stdProfil("gut", "", true).ModsOrdner})
	if w := ft.zustandClient(t); w.Pruefung != "ungeprueft" {
		t.Fatalf("vor der Prüfung: %+v", w)
	}
	ft.a.clientStart()
	if w := ft.zustandClient(t); w.Pruefung != "ok" {
		t.Fatalf("nach dem Start: %+v", w)
	}

	// Das Profil ist beim nächsten Öffnen des Reiters weg.
	c.setze(erkanntStd(), erkanntModrinth(), erkanntLeer(launcherprofile.Laby))
	if code, _ := ft.mit(t, "GET", "/v1/clientprofile?neu=1", ""); code != http.StatusOK {
		t.Fatalf("clientprofile: %d", code)
	}
	w := ft.zustandClient(t)
	if w.Pruefung != "fehlt" || !strings.Contains(w.Hinweis, "„Wanderwelt“ gibt es nicht mehr") {
		t.Fatalf("Profil weg: %+v", w)
	}
	if g := clientGemerkt(); g.Profil != "gut" {
		t.Errorf("die Wahl wurde stillschweigend verworfen: %+v", g)
	}

	// Es ist wieder da, aber ohne Fabric.
	c.setze(erkanntStd(stdProfil("gut", "Wanderwelt", false)), erkanntModrinth(), erkanntLeer(launcherprofile.Laby))
	ft.mit(t, "GET", "/v1/clientprofile?neu=1", "")
	if w := ft.zustandClient(t); w.Pruefung != "inkompatibel" || !strings.Contains(w.Hinweis, "nicht mehr kompatibel: Loader: Vanilla") {
		t.Fatalf("inkompatibel: %+v", w)
	}

	// Der Launcher ist deinstalliert.
	c.setze(erkanntLeer(launcherprofile.Standard), erkanntModrinth(), erkanntLeer(launcherprofile.Laby))
	ft.mit(t, "GET", "/v1/clientprofile?neu=1", "")
	if w := ft.zustandClient(t); w.Pruefung != "fehlt" || !strings.Contains(w.Hinweis, "Standard-Minecraft-Launcher ist auf diesem PC nicht mehr zu finden") {
		t.Fatalf("Launcher weg: %+v", w)
	}
}

// Ändert sich der Mods-Ordner eines gewählten Profils (Name oder Pfad), zieht
// die Instanz den gespeicherten Wert nach.
func TestClientWahlZiehtModsOrdnerNach(t *testing.T) {
	probeAnzeige(t)
	p := stdProfil("gut", "Wanderwelt", true)
	c := ersetzeClient(t, erkanntStd(p))
	ft := startFenster(t, nil)
	setClientGemerkt(clientGewaehlt{"standard", "gut", "Alter Name", `C:\alt\mods`})
	p.Name, p.ModsOrdner = "Neuer Name", `C:\neu\mods`
	c.setze(erkanntStd(p))
	ft.a.clientStart()
	if g := clientGemerkt(); g.Name != "Neuer Name" || g.Mods != `C:\neu\mods` {
		t.Fatalf("nicht nachgezogen: %+v", g)
	}
	// Ein inkompatibles Profil wird nicht nachgezogen: der letzte gute Stand bleibt.
	p.Kompatibel, p.Grund, p.ModsOrdner = false, "Loader: Vanilla", `C:\x\mods`
	c.setze(erkanntStd(p))
	ft.a.clientErkennen(true)
	if g := clientGemerkt(); g.Mods != `C:\neu\mods` {
		t.Fatalf("inkompatibles Profil nachgezogen: %+v", g)
	}
}

// POST /v1/fabricinstall: nur mit gefundenem Standard-Launcher; installiert
// für die Zielversion, stellt das Launcher-Profil um, liest neu ein.
func TestFabricInstallAktion(t *testing.T) {
	probeAnzeige(t)
	t.Run("ohne Standard-Launcher", func(t *testing.T) {
		c := ersetzeClient(t, erkanntLeer(launcherprofile.Standard), erkanntModrinth(), erkanntLeer(launcherprofile.Laby))
		ft := startFenster(t, nil)
		code, body := ft.mit(t, "POST", "/v1/fabricinstall", "")
		if code != http.StatusConflict || !strings.Contains(fehlerText(t, body), "Standard-Minecraft-Launcher wurde nicht gefunden") {
			t.Fatalf("%d %q", code, body)
		}
		if len(c.installiert) != 0 || len(c.profilFuer) != 0 {
			t.Errorf("trotzdem installiert: %v %v", c.installiert, c.profilFuer)
		}
	})
	t.Run("gelingt", func(t *testing.T) {
		e := erkanntStd(stdProfil("p", "Wanderwelt", false))
		e.FabricFehlt = true
		c := ersetzeClient(t, e, erkanntModrinth(), erkanntLeer(launcherprofile.Laby))
		ft := startFenster(t, nil)
		vorher := c.zaehler()
		code, body := ft.mit(t, "POST", "/v1/fabricinstall", `{"pfad":"C:\\Windows"}`) // Körper wird nicht beachtet
		if code != http.StatusOK {
			t.Fatalf("%d %q", code, body)
		}
		var r fensterapi.FabricErgebnis
		if err := json.Unmarshal([]byte(body), &r); err != nil {
			t.Fatal(err)
		}
		if r.ID != "fabric-loader-0.20.1-26.2" || !r.Neu || r.Hinweis != "" {
			t.Errorf("Ergebnis %+v", r)
		}
		if len(c.installiert) != 1 || c.installiert[0] != "26.2" || len(c.profilFuer) != 1 || c.profilFuer[0] != "26.2" {
			t.Errorf("installiert %v, Profil %v", c.installiert, c.profilFuer)
		}
		if c.zaehler() <= vorher+1 {
			t.Errorf("danach nicht neu erkannt (%d → %d)", vorher, c.zaehler())
		}
	})
	t.Run("Installation scheitert", func(t *testing.T) {
		c := ersetzeClient(t, erkanntStd(), erkanntModrinth(), erkanntLeer(launcherprofile.Laby))
		c.installFehl = errors.New("Der Fabric-Metadienst ist nicht erreichbar: Zeitüberschreitung")
		ft := startFenster(t, nil)
		code, body := ft.mit(t, "POST", "/v1/fabricinstall", "")
		if code != http.StatusInternalServerError || !strings.Contains(fehlerText(t, body), "Fabric-Metadienst ist nicht erreichbar") {
			t.Fatalf("%d %q", code, body)
		}
		if len(c.profilFuer) != 0 {
			t.Errorf("Profil trotz Fehler umgestellt: %v", c.profilFuer)
		}
	})
	t.Run("Profil lässt sich nicht umstellen", func(t *testing.T) {
		for name, fehl := range map[string]error{
			"Launcher nie gestartet": &fs.PathError{Op: "x", Path: "y", Err: fs.ErrNotExist},
			"anderer Fehler":         errors.New("gesperrt"),
		} {
			c := ersetzeClient(t, erkanntStd(), erkanntModrinth(), erkanntLeer(launcherprofile.Laby))
			c.profilFehl = fehl
			ft := startFenster(t, nil)
			code, body := ft.mit(t, "POST", "/v1/fabricinstall", "")
			var r fensterapi.FabricErgebnis
			if err := json.Unmarshal([]byte(body), &r); err != nil || code != http.StatusOK || !r.Neu || r.Hinweis == "" {
				t.Fatalf("%s: %d %q", name, code, body)
			}
			if name == "anderer Fehler" && !strings.Contains(r.Hinweis, "gesperrt") {
				t.Errorf("%s: Hinweis %q", name, r.Hinweis)
			}
		}
	})
	t.Run("läuft schon", func(t *testing.T) {
		c := ersetzeClient(t, erkanntStd(), erkanntModrinth(), erkanntLeer(launcherprofile.Laby))
		c.installWart, c.installBegonnen = make(chan struct{}), make(chan struct{})
		ft := startFenster(t, nil)
		var erster atomic.Int32
		fertig := make(chan struct{})
		go func() {
			code, _ := ft.mit(t, "POST", "/v1/fabricinstall", "")
			erster.Store(int32(code))
			close(fertig)
		}()
		select {
		case <-c.installBegonnen:
		case <-time.After(5 * time.Second):
			t.Fatal("Installation startet nicht")
		}
		code, body := ft.mit(t, "POST", "/v1/fabricinstall", "")
		if code != http.StatusConflict || !strings.Contains(fehlerText(t, body), "schon installiert") {
			t.Errorf("zweite Installation: %d %q", code, body)
		}
		close(c.installWart)
		<-fertig
		if erster.Load() != http.StatusOK {
			t.Errorf("erste Installation: %d", erster.Load())
		}
		if len(c.installiert) != 1 {
			t.Errorf("Installationen: %v", c.installiert)
		}
	})
}

// POST /v1/clientordner öffnet nur den Mods-Ordner des gewählten,
// kompatiblen Profils, nie einen Pfad aus der Anfrage.
func TestClientOrdnerAktion(t *testing.T) {
	probeAnzeige(t)
	spiel := t.TempDir()
	mods := filepath.Join(spiel, "mods")
	p := stdProfil("gut", "Wanderwelt", true)
	p.ModsOrdner = mods
	c := ersetzeClient(t, erkanntStd(p, stdProfil("alt", "Vanilla", false)))
	ft := startFenster(t, nil)
	geoeffnet := func() []string {
		ft.mu.Lock()
		defer ft.mu.Unlock()
		return append([]string(nil), ft.opened...)
	}

	if code, body := ft.mit(t, "POST", "/v1/clientordner", ""); code != http.StatusConflict || !strings.Contains(fehlerText(t, body), "Wähle zuerst ein Profil") {
		t.Fatalf("ohne Wahl: %d %q", code, body)
	}
	setClientGemerkt(clientGewaehlt{Launcher: "standard"})
	if code, _ := ft.mit(t, "POST", "/v1/clientordner", ""); code != http.StatusConflict {
		t.Fatalf("nur Launcher: %d", code)
	}

	// Gewählt, Ordner fehlt, Elternordner da: nur der eine Ordner entsteht.
	setClientGemerkt(clientGewaehlt{"standard", "gut", "Wanderwelt", mods})
	if code, body := ft.mit(t, "POST", "/v1/clientordner", `{"dir":"C:\\Windows"}`); code != http.StatusOK {
		t.Fatalf("öffnen: %d %q", code, body)
	}
	if g := geoeffnet(); len(g) != 1 || g[0] != mods {
		t.Fatalf("geöffnet: %v, erwartet %s", g, mods)
	}
	if fi, err := os.Stat(mods); err != nil || !fi.IsDir() {
		t.Fatalf("Mods-Ordner nicht angelegt: %v", err)
	}
	// Vorhanden: nur öffnen.
	if code, _ := ft.mit(t, "POST", "/v1/clientordner", ""); code != http.StatusOK || len(geoeffnet()) != 2 {
		t.Fatalf("zweites Öffnen: %d %v", code, geoeffnet())
	}

	// Elternordner fehlt: nichts wird angelegt (Laby vor dem ersten Start).
	tief := filepath.Join(spiel, "labymod-neo", "fabric", "26.2", "mods")
	p.ModsOrdner = tief
	c.setze(erkanntStd(p))
	ft.mit(t, "GET", "/v1/clientprofile?neu=1", "")
	if code, body := ft.mit(t, "POST", "/v1/clientordner", ""); code != http.StatusConflict || !strings.Contains(fehlerText(t, body), "entsteht erst") {
		t.Fatalf("Elternordner fehlt: %d %q", code, body)
	}
	if _, err := os.Stat(filepath.Join(spiel, "labymod-neo")); err == nil {
		t.Error("Ordnerkette angelegt")
	}
	// Relativer oder fehlender Pfad aus der Erkennung wird nicht geöffnet.
	for _, mo := range []string{"", `mods`, `..\mods`} {
		p.ModsOrdner = mo
		c.setze(erkanntStd(p))
		ft.mit(t, "GET", "/v1/clientprofile?neu=1", "")
		if code, _ := ft.mit(t, "POST", "/v1/clientordner", ""); code != http.StatusConflict {
			t.Errorf("Pfad %q: %d", mo, code)
		}
	}
	// Ein Datei statt Ordner.
	datei := filepath.Join(spiel, "keinordner")
	os.WriteFile(datei, nil, 0o644)
	p.ModsOrdner = datei
	c.setze(erkanntStd(p))
	ft.mit(t, "GET", "/v1/clientprofile?neu=1", "")
	if code, _ := ft.mit(t, "POST", "/v1/clientordner", ""); code != http.StatusConflict {
		t.Errorf("Datei: %d", code)
	}
	// Das gewählte Profil ist nicht mehr kompatibel.
	p.ModsOrdner, p.Kompatibel, p.Grund = mods, false, "Loader: Vanilla"
	c.setze(erkanntStd(p))
	ft.mit(t, "GET", "/v1/clientprofile?neu=1", "")
	n := len(geoeffnet())
	if code, _ := ft.mit(t, "POST", "/v1/clientordner", ""); code != http.StatusConflict || len(geoeffnet()) != n {
		t.Errorf("inkompatibel: %d, geöffnet %v", code, geoeffnet())
	}
}
