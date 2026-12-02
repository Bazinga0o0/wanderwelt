package app

// Sofort-Hinweis auf eine neue Starter-Version (selfUpdateHint): Der Status
// des Koordinators trägt Version und SHA-256; der Starter stößt das
// Selbst-Update gleich an, höchstens einmal je Stand.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/client"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

// hinweis ist der Hinweis zu release(version).
func hinweis(version string) *api.StarterHinweis {
	return &api.StarterHinweis{Version: version, SHA256: sha256Hex(releaseExe)}
}

// suGoSync lässt die angestoßene Prüfung sofort und im selben Goroutine
// laufen und zählt die Anstöße.
func suGoSync(t *testing.T) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	old := suGo
	suGo = func(f func()) { n.Add(1); f() }
	t.Cleanup(func() { suGo = old })
	return &n
}

// Neuere Version gemeldet: Die Prüfung startet gleich (nicht erst nach 6
// Stunden), lädt, prüft und übergibt wie sonst.
func TestHinweisStoesstAn(t *testing.T) {
	p := newSUProbe(t)
	anstoesse := suGoSync(t)
	k := newSUCoord(t, release("0.5.0"))
	writeInstalled(t, []byte("MZ alte Version 0.4.0"))
	a := suApp(t, k.c, "0.4.0")
	p.handOver(a)

	if !a.selfUpdateHint(hinweis("0.5.0")) {
		t.Fatal("kein Anstoß")
	}
	want := filepath.Join(group.Home(), "update", "wanderwelt-0.5.0.exe")
	if got := p.startedExes(); len(got) != 1 || got[0] != want {
		t.Fatalf("gestartet: %v\n%s", got, p.log())
	}
	if anstoesse.Load() != 1 || k.downloads.Load() != 1 || !a.isQuitting() {
		t.Fatalf("Anstöße %d, Downloads %d, endet %v", anstoesse.Load(), k.downloads.Load(), a.isQuitting())
	}
	p.note(t, "aktualisiert sich auf Version 0.5.0")
}

// Kein Anstoß bei gleicher oder älterer Version, bei allem, was keine
// Release-Version ist (Hinweis und eigene Version), bei kaputtem Hash, ohne
// Hinweis und vor Ab.
func TestHinweisKeinAnstoss(t *testing.T) {
	zukunft := time.Date(2026, 11, 23, 12, 0, 0, 0, time.Local).Add(time.Hour) // Uhr der Probe + 1 h
	for _, tc := range []struct {
		name, running string
		h             *api.StarterHinweis
	}{
		{"kein Hinweis", "0.4.0", nil},
		{"gleich", "0.5.0", hinweis("0.5.0")},
		{"gleich mit v", "v0.5.0", hinweis("0.5.0")},
		{"älter", "0.6.0", hinweis("0.5.0")},
		{"Hinweis dev", "0.4.0", hinweis("dev")},
		{"Hinweis Commit-Kurzform", "0.4.0", hinweis("1d27c24")},
		{"Hinweis Vorabversion", "0.4.0", hinweis("0.5.0-rc.1")},
		{"Hinweis leer", "0.4.0", hinweis("")},
		{"Hash kaputt", "0.4.0", &api.StarterHinweis{Version: "0.5.0", SHA256: "xyz"}},
		{"Hash fehlt", "0.4.0", &api.StarterHinweis{Version: "0.5.0"}},
		{"dev läuft", "dev", hinweis("0.5.0")},
		{"Commit-Kurzform läuft", "1d27c24", hinweis("0.5.0")},
		{"Snapshot läuft", "0.0.0-SNAPSHOT-1d27c24", hinweis("0.5.0")},
		{"Vorabversion läuft", "0.4.0-rc.1", hinweis("0.5.0")},
		{"vor Ab", "0.4.0", &api.StarterHinweis{Version: "0.5.0", SHA256: sha256Hex(releaseExe), Ab: zukunft}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newSUProbe(t)
			anstoesse := suGoSync(t)
			k := newSUCoord(t, release("0.5.0"))
			a := suApp(t, k.c, tc.running)
			if a.selfUpdateHint(tc.h) {
				t.Fatal("Anstoß")
			}
			if anstoesse.Load() != 0 || k.downloads.Load() != 0 || len(p.startedExes()) != 0 {
				t.Fatalf("Anstöße %d, Downloads %d, gestartet %v", anstoesse.Load(), k.downloads.Load(), p.startedExes())
			}
		})
	}
}

// Ab erreicht: der Anstoß kommt; das Manifest-Ab gilt auch für die
// Schleife (selfUpdate selbst lädt vor Ab nichts).
func TestHinweisAb(t *testing.T) {
	p := newSUProbe(t)
	suGoSync(t)
	rel := release("0.5.0")
	rel.Ab = p.now.Add(time.Hour)
	k := newSUCoord(t, rel)
	a := suApp(t, k.c, "0.4.0")
	p.handOver(a)
	h := hinweis("0.5.0")
	h.Ab = rel.Ab
	if a.selfUpdateHint(h) {
		t.Fatal("Anstoß vor Ab")
	}
	runSelfUpdate(t, a) // die 6-Stunden-Schleife: vor Ab nichts laden
	if k.downloads.Load() != 0 || len(p.startedExes()) != 0 {
		t.Fatalf("vor Ab: Downloads %d, gestartet %v", k.downloads.Load(), p.startedExes())
	}
	p.advance(2 * time.Hour)
	if !a.selfUpdateHint(h) {
		t.Fatal("kein Anstoß nach Ab")
	}
	if len(p.startedExes()) != 1 {
		t.Fatalf("gestartet: %v\n%s", p.startedExes(), p.log())
	}
}

// Derselbe gemeldete Stand stößt je Prozess höchstens einmal an (der Status
// kommt alle 30 s); ein anderer Stand wieder. Die 24-Stunden-Sperre in
// zustand.json wird hier weggeräumt, damit nur die Einmal-Sperre wirkt.
func TestHinweisNurEinmalJeStand(t *testing.T) {
	p := newSUProbe(t)
	selfUpdateHandover = 20 * time.Millisecond // keine Übergabe: Fehler, weiter
	anstoesse := suGoSync(t)
	k := newSUCoord(t, release("0.5.0"))
	a := suApp(t, k.c, "0.4.0")

	if !a.selfUpdateHint(hinweis("0.5.0")) {
		t.Fatal("kein erster Anstoß")
	}
	if len(p.startedExes()) != 1 {
		t.Fatalf("gestartet: %v\n%s", p.startedExes(), p.log())
	}
	for range 3 {
		os.Remove(filepath.Join(updateDir(), updateStateFile))
		if a.selfUpdateHint(hinweis("0.5.0")) {
			t.Fatal("zweiter Anstoß für denselben Stand")
		}
	}
	if anstoesse.Load() != 1 || len(p.startedExes()) != 1 {
		t.Fatalf("Anstöße %d, gestartet %v", anstoesse.Load(), p.startedExes())
	}
	// Ein anderer Stand (neuer Hash) stößt wieder an.
	h := hinweis("0.6.0")
	h.SHA256 = sha256Hex([]byte("anderer Stand"))
	os.Remove(filepath.Join(updateDir(), updateStateFile))
	if !a.selfUpdateHint(h) || anstoesse.Load() != 2 {
		t.Fatalf("anderer Stand stößt nicht an (%d)", anstoesse.Load())
	}
}

// Nie zwei Prüfungen gleichzeitig: Solange eine wartet (der PC hostet), tut
// weder ein weiterer Hinweis noch die Schleife etwas. Die Datei ist schon
// geladen (vorgemerkt), gestartet wird erst, wenn der PC frei ist.
func TestHinweisWartetBeiHostenUndSperrt(t *testing.T) {
	p := newSUProbe(t)
	k := newSUCoord(t, release("0.5.0"))
	a := suApp(t, k.c, "0.4.0")
	p.handOver(a)
	a.mu.Lock()
	a.hostCancel = func() {}
	a.mu.Unlock()

	if !a.selfUpdateHint(hinweis("0.5.0")) { // echtes go: suGo unverändert
		t.Fatal("kein Anstoß")
	}
	deadline := time.Now().Add(5 * time.Second)
	for p.count("wartet, bis dieser PC frei ist") == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("wartet nicht:\n%s", p.log())
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if len(p.startedExes()) != 0 || k.downloads.Load() != 1 {
		t.Fatalf("gestartet %v, Downloads %d (Laden vor dem Warten, Start erst danach)", p.startedExes(), k.downloads.Load())
	}
	if _, err := os.Stat(filepath.Join(updateDir(), "wanderwelt-0.5.0.exe")); err != nil {
		t.Fatalf("Datei liegt nicht bereit: %v", err)
	}
	// Weder Schleife noch weiterer Hinweis (anderer Stand) starten eine zweite.
	tot, abbruch := context.WithCancel(a.ctx) // endet sofort, falls sie doch läuft
	abbruch()
	if a.selfUpdateGuarded(tot, "") {
		t.Fatal("Schleife startet neben der laufenden Prüfung")
	}
	h := hinweis("0.6.0")
	h.SHA256 = sha256Hex([]byte("anderer Stand"))
	if a.selfUpdateHint(h) {
		t.Fatal("zweite Prüfung neben der laufenden")
	}
	if k.downloads.Load() != 1 {
		t.Fatalf("%d Downloads", k.downloads.Load())
	}

	a.mu.Lock()
	a.hostCancel = nil
	a.mu.Unlock()
	deadline = time.Now().Add(5 * time.Second)
	for len(p.startedExes()) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("kein Start nach dem Hosten:\n%s", p.log())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(p.startedExes()) != 1 {
		t.Fatalf("gestartet: %v", p.startedExes())
	}
	// Die Prüfung läuft aus (sie wartet auf das Ende der Instanz).
	for deadline = time.Now().Add(5 * time.Second); a.suRunning(); {
		if time.Now().After(deadline) {
			t.Fatal("die Prüfung endet nicht")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (a *App) suRunning() bool {
	a.su.mu.Lock()
	defer a.su.mu.Unlock()
	return a.su.running
}

// pollStatus (mit echtem Client): Eine alte Antwort ohne Feld stößt nichts
// an; die neue Antwort stößt einmal an, auch nach weiteren Abrufen nicht
// noch einmal.
func TestPollStatusHinweis(t *testing.T) {
	newSUProbe(t)
	var body atomic.Value
	var manifestAbrufe atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/status":
			w.Write(body.Load().([]byte))
		case "/v1/manifest":
			manifestAbrufe.Add(1)
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(ts.Close)
	anstoesse := suGoSync(t)
	a := busyApp(t, client.New(&group.Group{Coordinator: ts.URL, DevIdentityEmail: "x@example.org"}))
	a.version = "0.4.0"
	a.me = &api.Me{Email: "x@example.org"}

	// Antwort eines älteren Koordinators.
	body.Store([]byte(`{"host_ready":false,"players":[],"head_generation":1,"world_id":"w","minecraft_address":"a"}`))
	a.pollStatus(false)
	a.pollStatus(false)
	if anstoesse.Load() != 0 || manifestAbrufe.Load() != 0 {
		t.Fatalf("alte Antwort: Anstöße %d, Manifest-Abrufe %d", anstoesse.Load(), manifestAbrufe.Load())
	}

	// Neue Antwort mit Hinweis.
	b, err := json.Marshal(api.Status{Players: []string{}, Starter: hinweis("0.5.0")})
	if err != nil {
		t.Fatal(err)
	}
	body.Store(b)
	for range 4 {
		a.pollStatus(false)
	}
	if anstoesse.Load() != 1 || manifestAbrufe.Load() != 1 {
		t.Fatalf("neue Antwort: Anstöße %d, Manifest-Abrufe %d, erwartet je 1", anstoesse.Load(), manifestAbrufe.Load())
	}
}
