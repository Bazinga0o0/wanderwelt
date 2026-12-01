package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/bench"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/host"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/mcserver"
)

// weitenAufrufe merkt sich die Aufrufe von setzeWeitenFn.
type weitenAufrufe struct {
	mu     sync.Mutex
	aufruf [][2]int
	srvs   []mcserver.Server
	err    error
}

func (w *weitenAufrufe) liste() [][2]int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([][2]int(nil), w.aufruf...)
}

// fakeWeiten ersetzt setzeWeitenFn; err ist, was der Aufruf liefert.
func fakeWeiten(t *testing.T, err error) *weitenAufrufe {
	t.Helper()
	w := &weitenAufrufe{err: err}
	old := setzeWeitenFn
	setzeWeitenFn = func(_ context.Context, srv mcserver.Server, sicht, simulation int) error {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.aufruf = append(w.aufruf, [2]int{sicht, simulation})
		w.srvs = append(w.srvs, srv)
		return w.err
	}
	t.Cleanup(func() { setzeWeitenFn = old })
	return w
}

// weitenApp: eine App mit gespeichertem Ausgangsprofil. hostet: dieser PC
// hostet; laeuft: der Server ist bereit (sonst startet er noch).
func weitenApp(t *testing.T, hostet, laeuft bool) (*App, api.Profile) {
	t.Helper()
	a := takeoverApp(t)
	p := bench.DefaultProfile()
	p.ViewDistance, p.SimulationDistance = 10, 8
	if err := bench.SaveProfile(p); err != nil {
		t.Fatal(err)
	}
	if hostet {
		srv := &watchedServer{}
		srv.laeuft.Store(laeuft)
		a.mu.Lock()
		a.hostCancel, a.hostSrv = func() {}, srv
		a.mu.Unlock()
	}
	return a, p
}

func geladen(t *testing.T) api.Profile {
	t.Helper()
	p, err := bench.LoadProfile()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// (a) Ohne Hosten: gespeichert, aber kein Aufruf.
func TestWeitenOhneHostenKeinAufruf(t *testing.T) {
	w := fakeWeiten(t, nil)
	a, p := weitenApp(t, false, false)
	p.ViewDistance = 14
	hinweis, err := a.saveProfileLive(t.Context(), p)
	if err != nil || hinweis != "" {
		t.Fatalf("Hinweis %q, Fehler %v", hinweis, err)
	}
	if got := w.liste(); len(got) != 0 {
		t.Fatalf("Aufrufe ohne Hosten: %v", got)
	}
	if geladen(t) != p {
		t.Fatalf("Profil nicht gespeichert: %+v", geladen(t))
	}
}

// (b) Beim Hosten mit geänderter Weite: ein Aufruf mit den neuen Werten, auf
// dem laufenden Server dieser Sitzung.
func TestWeitenBeimHostenEinAufruf(t *testing.T) {
	w := fakeWeiten(t, nil)
	a, p := weitenApp(t, true, true)
	p.ViewDistance, p.SimulationDistance = 14, 9
	hinweis, err := a.saveProfileLive(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Gilt sofort: Sichtweite 14, Simulationsweite 9."; hinweis != want {
		t.Fatalf("Hinweis %q, erwartet %q", hinweis, want)
	}
	got := w.liste()
	if len(got) != 1 || got[0] != [2]int{14, 9} {
		t.Fatalf("Aufrufe %v, erwartet einmal 14/9", got)
	}
	a.mu.Lock()
	srv := a.hostSrv
	a.mu.Unlock()
	if w.srvs[0] != mcserver.Server(srv) {
		t.Fatal("nicht auf dem Server der laufenden Sitzung aufgerufen")
	}
	if geladen(t) != p {
		t.Fatalf("Profil nicht gespeichert: %+v", geladen(t))
	}
	// Nur die Simulationsweite geändert: auch ein Aufruf, mit beiden Werten.
	p.SimulationDistance = 12
	if _, err := a.saveProfileLive(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if got := w.liste(); len(got) != 2 || got[1] != [2]int{14, 12} {
		t.Fatalf("Aufrufe %v", got)
	}
}

// (c) Beim Hosten ohne Weiten-Änderung (nur RAM): kein Aufruf, kein Hinweis.
func TestWeitenUnveraendertKeinAufruf(t *testing.T) {
	w := fakeWeiten(t, nil)
	a, p := weitenApp(t, true, true)
	p.XmxMB += 1024
	hinweis, err := a.saveProfileLive(t.Context(), p)
	if err != nil || hinweis != "" {
		t.Fatalf("Hinweis %q, Fehler %v", hinweis, err)
	}
	if got := w.liste(); len(got) != 0 {
		t.Fatalf("Aufrufe: %v", got)
	}
	if geladen(t) != p {
		t.Fatal("Profil nicht gespeichert")
	}
}

// (d) Alte Mod: Profil gespeichert, Hinweis auf den nächsten Start. Das
// Speichern ist nicht rückgängig, der Aufruf kein Fehler der Aktion.
func TestWeitenModAlt(t *testing.T) {
	w := fakeWeiten(t, mcserver.ErrWeitenModAlt)
	a, p := weitenApp(t, true, true)
	p.ViewDistance = 16
	hinweis, err := a.saveProfileLive(t.Context(), p)
	if err != nil {
		t.Fatalf("Fehler der Aktion: %v", err)
	}
	want := "Gespeichert. Die Server-Mod ist noch die alte – die neuen Weiten gelten nach dem nächsten Start des Servers."
	if hinweis != want {
		t.Fatalf("Hinweis %q", hinweis)
	}
	if len(w.liste()) != 1 {
		t.Fatalf("Aufrufe %v", w.liste())
	}
	if geladen(t) != p {
		t.Fatal("Profil nicht gespeichert")
	}
	// Auch ein eingewickelter Fehler zählt.
	w.mu.Lock()
	w.err = errors.Join(errors.New("x"), mcserver.ErrWeitenModAlt)
	w.mu.Unlock()
	p.ViewDistance = 17
	if hinweis, _ := a.saveProfileLive(t.Context(), p); hinweis != want {
		t.Fatalf("eingewickelt: %q", hinweis)
	}
}

// (e) Anderer Fehler: Profil gespeichert, Fehlertext im Hinweis.
func TestWeitenAndererFehler(t *testing.T) {
	fakeWeiten(t, errors.New("Der Server hat andere Weiten gesetzt als gewünscht"))
	a, p := weitenApp(t, true, true)
	p.SimulationDistance = 6
	hinweis, err := a.saveProfileLive(t.Context(), p)
	if err != nil {
		t.Fatalf("Fehler der Aktion: %v", err)
	}
	want := "Gespeichert, aber die laufende Welt konnte nicht umgestellt werden: Der Server hat andere Weiten gesetzt als gewünscht"
	if hinweis != want {
		t.Fatalf("Hinweis %q", hinweis)
	}
	if geladen(t) != p {
		t.Fatal("Profil nicht gespeichert")
	}
}

// (f) Der Server läuft noch nicht (Start läuft): kein Aufruf, Profil
// gespeichert, kein Hinweis – es gilt beim Start.
func TestWeitenServerLaeuftNicht(t *testing.T) {
	w := fakeWeiten(t, nil)
	a, p := weitenApp(t, true, false)
	p.ViewDistance = 20
	hinweis, err := a.saveProfileLive(t.Context(), p)
	if err != nil || hinweis != "" {
		t.Fatalf("Hinweis %q, Fehler %v", hinweis, err)
	}
	if got := w.liste(); len(got) != 0 {
		t.Fatalf("Aufrufe: %v", got)
	}
	if geladen(t) != p {
		t.Fatal("Profil nicht gespeichert")
	}
}

// Ungültige Weiten: Fehler der Profilprüfung, nichts gespeichert, kein Aufruf.
func TestWeitenUngueltigKeinAufruf(t *testing.T) {
	w := fakeWeiten(t, nil)
	a, p := weitenApp(t, true, true)
	alt := p
	p.ViewDistance = 99
	if _, err := a.saveProfileLive(t.Context(), p); err == nil {
		t.Fatal("kein Fehler bei Sichtweite 99")
	}
	if got := w.liste(); len(got) != 0 {
		t.Fatalf("Aufrufe: %v", got)
	}
	if geladen(t) != alt {
		t.Fatal("Profil verändert")
	}
}

// Über die Steuerung: Die Antwort der Aktion „profil“ trägt das Profil wie
// bisher und zusätzlich „hinweis“ (nur wenn es einen gibt).
func TestProfilAntwortMitHinweis(t *testing.T) {
	fakeWeiten(t, nil)
	oldAC := onACPower
	t.Cleanup(func() { onACPower = oldAC })
	onACPower = func() bool { return false }
	ft := startFenster(t, nil)
	p := bench.DefaultProfile()
	p.ViewDistance, p.SimulationDistance = 10, 8
	if err := bench.SaveProfile(p); err != nil {
		t.Fatal(err)
	}
	srv := &watchedServer{}
	srv.laeuft.Store(true)
	ft.a.mu.Lock()
	ft.a.hostCancel, ft.a.hostSrv = func() {}, srv
	ft.a.mu.Unlock()

	p.ViewDistance = 13
	data, _ := json.Marshal(p)
	code, body := ft.mit(t, "POST", "/v1/profil", string(data))
	if code != http.StatusOK {
		t.Fatalf("%d %q", code, body)
	}
	var got struct {
		api.Profile
		Hinweis string `json:"hinweis"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Profile != p || got.Hinweis != "Gilt sofort: Sichtweite 13, Simulationsweite 8." {
		t.Fatalf("Antwort %q", body)
	}
	// Ohne Änderung der Weiten: kein Feld.
	p.XmxMB += 1024
	data, _ = json.Marshal(p)
	_, body = ft.mit(t, "POST", "/v1/profil", string(data))
	if strings.Contains(body, "hinweis") {
		t.Fatalf("Antwort ohne Weiten-Änderung hat einen Hinweis: %q", body)
	}
}

// Die App kommt an den Server der Sitzung (host.Deps.Server) und vergisst
// ihn mit dem Ende der Sitzung; „läuft“ gilt ab Start bis zum Stoppen.
func TestHostServerBekannt(t *testing.T) {
	got := fakeHostRun(t)
	a := takeoverApp(t)
	a.takeOver(&api.HandoverOffer{HandoverID: 1, LeaseID: 5, WorldID: "w-1", Port: 15566, From: api.HostInfo{MinecraftName: "Mara"}})
	var d host.Deps
	select {
	case d = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("keine Host-Sitzung")
	}
	a.mu.Lock()
	srv := a.hostSrv
	a.mu.Unlock()
	if srv == nil || mcserver.Server(srv) != d.Server {
		t.Fatalf("hostSrv %v, Deps.Server %v", srv, d.Server)
	}
	if srv.laeuft.Load() {
		t.Fatal("Server gilt vor dem Start als laufend")
	}
	a.endHosting("Test")
	waitFor(t, "Sitzung zu", func() bool { return !a.isHosting() })
	a.mu.Lock()
	rest := a.hostSrv
	a.mu.Unlock()
	if rest != nil {
		t.Fatal("hostSrv nach dem Ende der Sitzung noch gesetzt")
	}
}

type startStopServer struct {
	mcserver.Server
	startErr error
}

func (s startStopServer) Start(context.Context) error { return s.startErr }
func (s startStopServer) Stop(context.Context) error  { return nil }

// laeuft gilt erst nach einem gelungenen Start und endet mit Stop.
func TestWatchedServerLaeuft(t *testing.T) {
	w := &watchedServer{Server: startStopServer{startErr: errors.New("kaputt")}}
	if err := w.Start(t.Context()); err == nil || w.laeuft.Load() {
		t.Fatalf("misslungener Start: Fehler %v, läuft %v", err, w.laeuft.Load())
	}
	w = &watchedServer{Server: startStopServer{}}
	if err := w.Start(t.Context()); err != nil || !w.laeuft.Load() {
		t.Fatalf("Start: Fehler %v, läuft %v", err, w.laeuft.Load())
	}
	if err := w.Stop(t.Context()); err != nil || w.laeuft.Load() {
		t.Fatalf("Stop: Fehler %v, läuft %v", err, w.laeuft.Load())
	}
}
