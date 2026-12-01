package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/client"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/host"
)

// statusServer antwortet auf /v1/status mit *cur (JSON) und zählt die Abrufe.
func statusServer(t *testing.T, cur *atomic.Pointer[api.Status]) (*client.Client, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/status" {
			http.NotFound(w, r)
			return
		}
		n.Add(1)
		antwortJSON(w, http.StatusOK, cur.Load())
	}))
	t.Cleanup(srv.Close)
	return client.New(&group.Group{Coordinator: srv.URL, DevIdentityEmail: "lukas@example.org"}), &n
}

// Die Host-Sitzung dieses PCs hängt am Schluss-Stand fest (hostRun kehrt erst
// zurück, wenn finish geschlossen wird).
func haengendeSitzung(t *testing.T) (finish chan struct{}, started chan host.Deps) {
	t.Helper()
	finish, started = make(chan struct{}), make(chan host.Deps, 1)
	old, oldPrep := hostRun, takeoverPrepare
	hostRun = func(ctx context.Context, d host.Deps) error {
		started <- d
		<-ctx.Done()
		<-finish // Stop und Schluss-Stand laufen noch
		return nil
	}
	takeoverPrepare = func(a *App, ctx context.Context) (playInput, error) {
		return playInput{c: a.c, g: a.g, st: a.st, m: &api.Manifest{MinecraftVersion: "26.2"},
			profile: api.Profile{XmxMB: 4096}}, nil
	}
	t.Cleanup(func() { hostRun, takeoverPrepare = old, oldPrep })
	return finish, started
}

// Solange dieser PC den Server stoppt und den Schluss-Stand hochlädt, sagt das
// Fenster es (Zustand.HostBeendet); vorher und nachher nicht.
func TestZustandHostBeendet(t *testing.T) {
	notes := countNotify(t)
	finish, started := haengendeSitzung(t)
	var cur atomic.Pointer[api.Status]
	cur.Store(&api.Status{})
	c, _ := statusServer(t, &cur)
	a := takeoverApp(t)
	a.c = c
	a.takeOver(&api.HandoverOffer{HandoverID: 1, LeaseID: 5, WorldID: "w-1", Port: 15566, From: api.HostInfo{MinecraftName: "Mara"}})
	<-started
	waitFor(t, "hostet", a.isHosting)
	// Server läuft.
	a.mu.Lock()
	a.phase, a.detail = phHosting, ""
	a.mu.Unlock()
	if z := a.zustand(); !z.Hosting || z.HostBeendet {
		t.Fatalf("laufender Server: Hosting %v, HostBeendet %v", z.Hosting, z.HostBeendet)
	}
	a.endHosting("Test")
	if z := a.zustand(); !z.Hosting || !z.HostBeendet {
		t.Fatalf("beim Beenden: Hosting %v, HostBeendet %v", z.Hosting, z.HostBeendet)
	}
	close(finish)
	waitFor(t, "Sitzung zu", func() bool { return !a.isHosting() && strings.Contains(strings.Join(notes(), "|"), "Hosten beendet") })
	if z := a.zustand(); z.Hosting || z.HostBeendet {
		t.Fatalf("nach dem Ende: Hosting %v, HostBeendet %v", z.Hosting, z.HostBeendet)
	}
}

// Endet die Host-Sitzung, fragt der Starter den Status gleich neu ab: Bis zum
// nächsten Takt (30 s) stünde sonst der alte Host („startet die Welt …“) im
// Fenster.
func TestStatusGleichNachHostEnde(t *testing.T) {
	notes := countNotify(t)
	finish, started := haengendeSitzung(t)
	var cur atomic.Pointer[api.Status]
	cur.Store(&api.Status{Host: &api.HostInfo{ID: "x", MinecraftName: "Lukas"}}) // Stand vom Beenden
	c, n := statusServer(t, &cur)
	a := takeoverApp(t)
	a.c = c
	a.takeOver(&api.HandoverOffer{HandoverID: 1, LeaseID: 5, WorldID: "w-1", Port: 15566, From: api.HostInfo{MinecraftName: "Mara"}})
	<-started
	waitFor(t, "hostet", a.isHosting)
	a.pollStatus(false)
	if st := a.zustand().Status; st == nil || st.Host == nil {
		t.Fatalf("Status vor dem Ende: %+v", st)
	}
	before := n.Load()
	a.endHosting("Test")
	cur.Store(&api.Status{}) // der Koordinator kennt den Host nicht mehr
	close(finish)
	waitFor(t, "neuer Statusabruf", func() bool {
		st := a.zustand().Status
		return n.Load() > before && st != nil && st.Host == nil
	})
	waitFor(t, "Sitzung zu", func() bool { return !a.isHosting() && strings.Contains(strings.Join(notes(), "|"), "Hosten beendet") })
}

// Der Tooltip sagt bei einem Host, der aufhört, nie „startet die Welt …“.
func TestTrayStatusZeileHostBeendet(t *testing.T) {
	ich := &api.Me{ID: "i1", MinecraftName: "Lukas"}
	lukas := &api.HostInfo{ID: "i1", MinecraftName: "Lukas"}
	mara := &api.HostInfo{ID: "i2", MinecraftName: "Mara"}
	for _, tc := range []struct {
		name   string
		status *api.Status
		endet  bool
		want   string
	}{
		{"startet", &api.Status{Host: mara}, false, "Host: Mara · startet die Welt …"},
		{"läuft", &api.Status{Host: mara, HostReady: true, Players: []string{"Mara"}}, false, "Host: Mara · Spieler: Mara"},
		{"fremder Host beendet", &api.Status{Host: mara, HostEnding: true}, false, "Host: Mara · beendet gerade und lädt den Stand hoch"},
		{"eigener PC beendet, Koordinator meldet es nicht", &api.Status{Host: lukas}, true, "Host: Lukas · beendet gerade und lädt den Stand hoch"},
		{"eigener PC beendet, Status noch von vorher", &api.Status{Host: lukas, HostReady: true}, true, "Host: Lukas · beendet gerade und lädt den Stand hoch"},
		{"eigener PC lädt nur hoch, Host ist ein anderer", &api.Status{Host: mara}, true, "Host: Mara · startet die Welt …"},
		{"Übergabe", &api.Status{Host: lukas, Handover: &api.HandoverState{State: api.HandoverStarting, To: api.HostInfo{MinecraftName: "Mara"}}}, true, "Übergabe an Mara läuft …"},
	} {
		if got := trayStatusZeile(tc.status, nil, ich, false, tc.endet); got != tc.want {
			t.Errorf("%s: %q, erwartet %q", tc.name, got, tc.want)
		}
	}
}
