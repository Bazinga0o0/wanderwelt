package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/client"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

func TestLanSollPruefen(t *testing.T) {
	jetzt := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	const a, b = "192.168.178.40:25565", "192.168.178.41:25565"
	cases := []struct {
		name     string
		adresse  string
		letzte   string
		meldung  time.Time
		erwartet bool
	}{
		{"keine Adresse", "", "", time.Time{}, false},
		{"Adresse verschwunden trotz früherer Meldung", "", a, jetzt.Add(-time.Hour), false},
		{"erste Adresse", a, "", time.Time{}, true},
		{"gleiche Adresse frisch gemeldet", a, a, jetzt.Add(-time.Minute), false},
		{"gleiche Adresse knapp unter 5 Minuten", a, a, jetzt.Add(-lanErneuern + time.Second), false},
		{"gleiche Adresse genau 5 Minuten", a, a, jetzt.Add(-lanErneuern), true},
		{"gleiche Adresse alt", a, a, jetzt.Add(-time.Hour), true},
		{"andere Adresse sofort", b, a, jetzt.Add(-time.Second), true},
		{"Adresse ohne Meldungszeit", a, a, time.Time{}, true},
	}
	for _, c := range cases {
		if got := lanSollPruefen(c.adresse, c.letzte, c.meldung, jetzt); got != c.erwartet {
			t.Errorf("%s: %v, erwartet %v", c.name, got, c.erwartet)
		}
	}
}

// lanKoordinator zählt die Meldungen POST /v1/lan/reachable.
func lanKoordinator(t *testing.T, status int) (*client.Client, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/lan/reachable" {
			n.Add(1)
			if status >= 400 {
				http.Error(w, "abgelehnt", status)
				return
			}
			w.WriteHeader(status)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return client.New(&group.Group{Coordinator: srv.URL, Token: "t", DevIdentityEmail: "a@example.invalid"}), &n
}

func TestLanPruefenUndMelden(t *testing.T) {
	alt := lanDial
	t.Cleanup(func() { lanDial = alt })
	ctx := context.Background()
	const lan = "192.168.178.40:25565"

	c, n := lanKoordinator(t, http.StatusNoContent)

	// Nicht erreichbar: keine Meldung.
	lanDial = func(string, string, time.Duration) (net.Conn, error) { return nil, errors.New("timeout") }
	if err := lanPruefenUndMelden(ctx, c, lan); err == nil || n.Load() != 0 {
		t.Fatalf("err=%v, Meldungen=%d: erwartet Fehler ohne Meldung", err, n.Load())
	}

	// Erreichbar: Adresse und Zeitgrenze stimmen, die Prüfverbindung wird
	// geschlossen, der Koordinator bekommt eine Meldung.
	var gewaehlt string
	cl, srv := net.Pipe()
	defer srv.Close()
	lanDial = func(netz, adr string, d time.Duration) (net.Conn, error) {
		gewaehlt = netz + " " + adr
		if d != lanDialZeit {
			t.Errorf("Zeitgrenze %v", d)
		}
		return cl, nil
	}
	if err := lanPruefenUndMelden(ctx, c, lan); err != nil {
		t.Fatal(err)
	}
	if gewaehlt != "tcp "+lan || n.Load() != 1 {
		t.Errorf("gewählt %q, Meldungen %d", gewaehlt, n.Load())
	}
	if _, err := cl.Write([]byte("x")); err == nil {
		t.Error("Prüfverbindung wurde nicht geschlossen")
	}

	// Der Koordinator lehnt ab (409): Fehler kommt zurück.
	c409, _ := lanKoordinator(t, http.StatusConflict)
	cl2, srv2 := net.Pipe()
	defer srv2.Close()
	lanDial = func(string, string, time.Duration) (net.Conn, error) { return cl2, nil }
	if err := lanPruefenUndMelden(ctx, c409, lan); err == nil {
		t.Error("409 muss ein Fehler sein")
	}
}

func TestLanWaechterMeldetErneutNachFrist(t *testing.T) {
	alt := lanDial
	t.Cleanup(func() { lanDial = alt })
	lanDial = func(string, string, time.Duration) (net.Conn, error) {
		c, s := net.Pipe()
		s.Close()
		return c, nil
	}
	c, n := lanKoordinator(t, http.StatusNoContent)
	ctx := context.Background()
	w := &lanWaechter{}
	jetzt := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	mit := &api.Status{LanAddress: "192.168.178.40:25565"}
	ohne := &api.Status{}

	w.pruefen(ctx, c, ohne, jetzt) // keine Adresse: nichts
	w.pruefen(ctx, c, mit, jetzt)  // neu: melden
	w.pruefen(ctx, c, mit, jetzt.Add(time.Minute))
	if n.Load() != 1 {
		t.Fatalf("Meldungen = %d, erwartet 1", n.Load())
	}
	w.pruefen(ctx, c, mit, jetzt.Add(lanErneuern)) // Frist um: erneuern
	if n.Load() != 2 {
		t.Fatalf("Meldungen = %d, erwartet 2", n.Load())
	}
	// Adresse verschwindet und kommt zurück (neuer Host nach Übergabe): sofort wieder melden.
	w.pruefen(ctx, c, ohne, jetzt.Add(lanErneuern+time.Second))
	w.pruefen(ctx, c, mit, jetzt.Add(lanErneuern+2*time.Second))
	if n.Load() != 3 {
		t.Fatalf("Meldungen = %d, erwartet 3", n.Load())
	}
}
