package app

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/bench"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/mcserver"
)

// hostSrvVon liefert den Server der laufenden Host-Sitzung aus weitenApp.
func hostSrvVon(a *App) *watchedServer {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hostSrv
}

// (a) Ein Op ändert die Weiten im Spiel: Das Profil wird gespeichert, die
// laufende Welt nicht noch einmal umgestellt, das Log vermerkt es.
func TestWeitenImSpielWirdInsProfilUebernommen(t *testing.T) {
	w := fakeWeiten(t, nil)
	logs := captureLog(t)
	a, p := weitenApp(t, true, true)
	p.XmxMB += 512 // nur die Weiten dürfen sich ändern, der Rest bleibt, wie gespeichert
	if err := bench.SaveProfile(p); err != nil {
		t.Fatal(err)
	}

	a.weitenImSpiel(hostSrvVon(a), 14, 9)

	want := p
	want.ViewDistance, want.SimulationDistance = 14, 9
	if got := geladen(t); got != want {
		t.Fatalf("Profil %+v, erwartet %+v", got, want)
	}
	if got := w.liste(); len(got) != 0 {
		t.Fatalf("SetzeWeiten aufgerufen: %v", got)
	}
	if !strings.Contains(logs.String(), "Weiten im Spiel geändert: Sicht 14, Simulation 9 – ins Profil übernommen.") {
		t.Fatalf("Log ohne Vermerk:\n%s", logs.String())
	}
}

// (b) Gleiche Werte wie im Profil (etwa die Zeile der eigenen Änderung des
// Starters): nichts wird gespeichert, nichts geloggt.
func TestWeitenImSpielGleicheWerteTunNichts(t *testing.T) {
	w := fakeWeiten(t, nil)
	logs := captureLog(t)
	a, p := weitenApp(t, true, true)
	before, err := os.Stat(bench.ProfilePath())
	if err != nil {
		t.Fatal(err)
	}

	a.weitenImSpiel(hostSrvVon(a), p.ViewDistance, p.SimulationDistance)

	after, err := os.Stat(bench.ProfilePath())
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("Profil neu geschrieben")
	}
	if geladen(t) != p || len(w.liste()) != 0 {
		t.Fatalf("Profil %+v, Aufrufe %v", geladen(t), w.liste())
	}
	if strings.Contains(logs.String(), "ins Profil übernommen") {
		t.Fatalf("Log: %s", logs.String())
	}
}

// (d) Werte außerhalb 3–32 ändern nichts und werden geloggt.
func TestWeitenImSpielUngueltigeWerteWerdenIgnoriert(t *testing.T) {
	fakeWeiten(t, nil)
	for _, v := range [][2]int{{2, 9}, {9, 2}, {33, 9}, {9, 33}, {0, 0}, {-4, 9}, {9, -4}, {1 << 30, 9}} {
		logs := captureLog(t)
		a, p := weitenApp(t, true, true)
		a.weitenImSpiel(hostSrvVon(a), v[0], v[1])
		if geladen(t) != p {
			t.Errorf("%v: Profil geändert: %+v", v, geladen(t))
		}
		if !strings.Contains(logs.String(), "ignoriert") {
			t.Errorf("%v: nicht geloggt:\n%s", v, logs.String())
		}
	}
	// Die Grenzen selbst gelten.
	a, _ := weitenApp(t, true, true)
	a.weitenImSpiel(hostSrvVon(a), 3, 32)
	if got := geladen(t); got.ViewDistance != 3 || got.SimulationDistance != 32 {
		t.Fatalf("Grenzwerte nicht übernommen: %+v", got)
	}
}

// (e) Hostet dieser PC nicht (Nachlauf nach dem Stop, Server noch nicht
// bereit, anderer Server): ignoriert.
func TestWeitenImSpielOhneHostenIgnoriert(t *testing.T) {
	fakeWeiten(t, nil)
	t.Run("keine Sitzung", func(t *testing.T) {
		a, p := weitenApp(t, false, false)
		a.weitenImSpiel(&watchedServer{}, 14, 9)
		if geladen(t) != p {
			t.Fatalf("Profil geändert: %+v", geladen(t))
		}
	})
	t.Run("Server nach Stop", func(t *testing.T) {
		a, p := weitenApp(t, true, true)
		srv := hostSrvVon(a)
		srv.laeuft.Store(false) // Stop läuft schon
		a.weitenImSpiel(srv, 14, 9)
		if geladen(t) != p {
			t.Fatalf("Profil geändert: %+v", geladen(t))
		}
	})
	t.Run("Sitzung beendet", func(t *testing.T) {
		a, p := weitenApp(t, true, true)
		srv := hostSrvVon(a)
		a.mu.Lock()
		a.hostCancel, a.hostSrv = nil, nil
		a.mu.Unlock()
		a.weitenImSpiel(srv, 14, 9)
		if geladen(t) != p {
			t.Fatalf("Profil geändert: %+v", geladen(t))
		}
	})
	t.Run("Server einer früheren Sitzung", func(t *testing.T) {
		a, p := weitenApp(t, true, true)
		alt := &watchedServer{}
		alt.laeuft.Store(true)
		a.weitenImSpiel(alt, 14, 9)
		if geladen(t) != p {
			t.Fatalf("Profil geändert: %+v", geladen(t))
		}
	})
	t.Run("Server startet noch", func(t *testing.T) {
		a, p := weitenApp(t, true, false)
		a.weitenImSpiel(hostSrvVon(a), 14, 9)
		if geladen(t) != p {
			t.Fatalf("Profil geändert: %+v", geladen(t))
		}
	})
}

// (f) Profil nicht lesbar: geloggt, kein Absturz, nichts überschrieben.
func TestWeitenImSpielProfilUnlesbar(t *testing.T) {
	fakeWeiten(t, nil)
	logs := captureLog(t)
	a, _ := weitenApp(t, true, true)
	if err := os.Remove(bench.ProfilePath()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(bench.ProfilePath(), 0o755); err != nil { // Lesen scheitert
		t.Fatal(err)
	}
	a.weitenImSpiel(hostSrvVon(a), 14, 9)
	if !strings.Contains(logs.String(), "Weiten im Spiel") {
		t.Fatalf("nicht geloggt:\n%s", logs.String())
	}
}

// (f) Speichern scheitert: geloggt, kein Absturz, kein Vermerk „übernommen“.
func TestWeitenImSpielSpeichernScheitert(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("schreibgeschützte Datei lässt sich nur unter Windows nicht ersetzen")
	}
	fakeWeiten(t, nil)
	logs := captureLog(t)
	a, p := weitenApp(t, true, true)
	if err := os.Chmod(bench.ProfilePath(), 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(bench.ProfilePath(), 0o644) })
	a.weitenImSpiel(hostSrvVon(a), 14, 9)
	if !strings.Contains(logs.String(), "Weiten im Spiel") || strings.Contains(logs.String(), "übernommen.") {
		t.Fatalf("Log:\n%s", logs.String())
	}
	if geladen(t) != p {
		t.Fatalf("Profil geändert: %+v", geladen(t))
	}
}

// Der Fabric-Server bietet den Rückruf an, den startHost verdrahtet.
func TestFabricBietetWeitenRueckruf(t *testing.T) {
	if _, ok := mcserver.NewFabric().(interface {
		OnWeitenImSpiel(func(sicht, simulation int))
	}); !ok {
		t.Fatal("mcserver.NewFabric() hat OnWeitenImSpiel nicht mehr; startHost verdrahtet dann nichts")
	}
}
