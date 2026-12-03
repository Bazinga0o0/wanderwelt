package host

import (
	"errors"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

const lanAdresse = "192.168.178.40:25565"

// lanCloser zählt Close.
type lanCloser struct{ n atomic.Int32 }

func (c *lanCloser) Close() error { c.n.Add(1); return nil }

// lanEnv ist eine Sitzung mit LAN-Weiterleiter (ein Fake) und Zugriff auf
// die Sitzung.
type lanEnv struct {
	*hostEnv
	sess   atomic.Pointer[Session]
	closer *lanCloser
	starts atomic.Int32
}

// newLanEnv: Alex ist online; der Koordinator antwortet mit lanOK und
// lanPlayers. fail: Der Weiterleiter lässt sich nicht starten.
func newLanEnv(t *testing.T, lanOK bool, lanPlayers []string, fail error) *lanEnv {
	t.Helper()
	e := &lanEnv{hostEnv: newHostEnv(t, []string{"Alex"}), closer: &lanCloser{}}
	e.co.hbResp.Store(&api.HeartbeatResponse{LanOK: lanOK, LanPlayers: lanPlayers})
	e.d.OnSession = func(s *Session) { e.sess.Store(s) }
	e.d.LanWeiterleiter = func() (string, io.Closer, error) {
		e.starts.Add(1)
		if fail != nil {
			return "", nil, fail
		}
		return lanAdresse, e.closer, nil
	}
	return e
}

// beitritt meldet einen Beitritt und lässt die Sitzung ihn verarbeiten (samt
// einem dadurch gestarteten Befehl).
func (e *lanEnv) beitritt(t *testing.T, name, ip string) {
	t.Helper()
	e.drv.resync()
	e.sess.Load().Beitritt(name, ip)
	e.drv.advanceTo(e.drv.now() + time.Second)
}

func (e *lanEnv) transfers() []string {
	var out []string
	for _, c := range e.srv.commands() {
		if strings.HasPrefix(c, "transfer ") {
			out = append(out, c)
		}
	}
	return out
}

func (e *lanEnv) ende(t *testing.T, r *runner) {
	t.Helper()
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatalf("Run = %v", err)
	}
}

// Die Adresse geht erst ins Lebenszeichen, wenn der Koordinator sie kennt
// (LanOK): Ein älterer lehnt das Feld mit 400 ab.
func TestLanAdresseErstNachLanOK(t *testing.T) {
	e := newLanEnv(t, true, nil, nil)
	r := e.start(t)
	e.drv.advanceTo(35 * time.Second)
	got := e.co.heartbeatLanAddrs()
	if len(got) < 3 || got[0] != "" || got[len(got)-1] != lanAdresse {
		t.Fatalf("lan_address je Lebenszeichen %q, erwartet erst leer, dann %q", got, lanAdresse)
	}
	if n := e.starts.Load(); n != 1 {
		t.Fatalf("Weiterleiter %d-mal gestartet, erwartet 1", n)
	}
	e.ende(t, r)
}

// Ein Koordinator ohne LanOK bekommt die Adresse nie.
func TestLanAdresseNieOhneLanOK(t *testing.T) {
	e := newLanEnv(t, false, nil, nil)
	r := e.start(t)
	e.drv.advanceTo(35 * time.Second)
	if got := e.co.heartbeatLanAddrs(); len(got) == 0 || slices.ContainsFunc(got, func(a string) bool { return a != "" }) {
		t.Fatalf("lan_address %q, erwartet nie gesetzt", got)
	}
	e.ende(t, r)
}

func TestLanTransferEinmal(t *testing.T) {
	e := newLanEnv(t, true, []string{"alex"}, nil)
	r := e.start(t)
	e.drv.advanceTo(15 * time.Second)
	e.beitritt(t, "Alex", "127.0.0.1")
	want := []string{"transfer 192.168.178.40 25565 Alex"}
	if got := e.transfers(); !slices.Equal(got, want) {
		t.Fatalf("Befehle %q, erwartet %q", got, want)
	}
	e.beitritt(t, "Alex", "127.0.0.1")
	e.drv.advanceTo(45 * time.Second)
	if got := e.transfers(); !slices.Equal(got, want) {
		t.Fatalf("Befehle nach zweitem Beitritt %q, erwartet weiter %q", got, want)
	}
	e.ende(t, r)
}

// Kommt der Spieler nach dem Transfer über den Weiterleiter an, hat der
// Transfer geklappt: Die Sperre fällt, und kommt er später (Relog, Absturz)
// wieder über die Domain, wird er erneut umgeleitet.
func TestLanTransferErneutNachLanAnkunft(t *testing.T) {
	e := newLanEnv(t, true, []string{"alex"}, nil)
	r := e.start(t)
	e.drv.advanceTo(15 * time.Second)
	e.beitritt(t, "Alex", "127.0.0.1")
	e.beitritt(t, "Alex", "127.0.0.2") // Ankunft über den Weiterleiter
	if got := e.transfers(); len(got) != 1 {
		t.Fatalf("Befehle %q, erwartet einen (LAN-Ankunft löst nichts aus)", got)
	}
	e.beitritt(t, "Alex", "127.0.0.1") // Relog über die Domain
	want := []string{"transfer 192.168.178.40 25565 Alex", "transfer 192.168.178.40 25565 Alex"}
	if got := e.transfers(); !slices.Equal(got, want) {
		t.Fatalf("Befehle %q, erwartet %q", got, want)
	}
	e.ende(t, r)
}

// Ohne LAN-Ankunft dazwischen bleibt die Sperre (kein Loop, wenn die
// Weiterleitung nicht klappt).
func TestLanKeinZweiterTransferOhneLanAnkunft(t *testing.T) {
	e := newLanEnv(t, true, []string{"alex"}, nil)
	r := e.start(t)
	e.drv.advanceTo(15 * time.Second)
	e.beitritt(t, "Alex", "127.0.0.1")
	e.beitritt(t, "Alex", "127.0.0.1")
	e.drv.advanceTo(45 * time.Second)
	if got := e.transfers(); len(got) != 1 {
		t.Fatalf("Befehle %q, erwartet genau einen", got)
	}
	e.ende(t, r)
}

func TestLanKeinTransferUeberWeiterleiter(t *testing.T) {
	e := newLanEnv(t, true, []string{"alex"}, nil)
	r := e.start(t)
	e.drv.advanceTo(15 * time.Second)
	e.beitritt(t, "Alex", "127.0.0.2")
	e.drv.advanceTo(45 * time.Second)
	if got := e.transfers(); len(got) != 0 {
		t.Fatalf("Befehle %q, erwartet keine (kam über den Weiterleiter)", got)
	}
	e.ende(t, r)
}

// Ohne Meldung des Koordinators kein Transfer; kommt sie später und der
// Spieler ist noch online, folgt er.
func TestLanTransferNachMeldung(t *testing.T) {
	e := newLanEnv(t, true, nil, nil)
	r := e.start(t)
	e.drv.advanceTo(15 * time.Second)
	e.beitritt(t, "Alex", "127.0.0.1")
	if got := e.transfers(); len(got) != 0 {
		t.Fatalf("Befehle %q vor der Meldung, erwartet keine", got)
	}
	e.co.hbResp.Store(&api.HeartbeatResponse{LanOK: true, LanPlayers: []string{"Alex"}})
	e.drv.advanceTo(e.drv.now() + 25*time.Second)
	want := []string{"transfer 192.168.178.40 25565 Alex"}
	if got := e.transfers(); !slices.Equal(got, want) {
		t.Fatalf("Befehle %q nach der Meldung, erwartet %q", got, want)
	}
	e.ende(t, r)
}

// Ist der Spieler beim Lebenszeichen mit der Meldung nicht mehr online, wird
// er nicht weitergeschickt.
func TestLanKeinTransferOffline(t *testing.T) {
	e := newLanEnv(t, true, nil, nil)
	r := e.start(t)
	e.drv.advanceTo(15 * time.Second)
	e.beitritt(t, "Alex", "127.0.0.1")
	e.srv.setPlayers()
	e.drv.advanceTo(e.drv.now() + 20*time.Second) // Spielerliste ist leer
	e.co.hbResp.Store(&api.HeartbeatResponse{LanOK: true, LanPlayers: []string{"Alex"}})
	e.drv.advanceTo(e.drv.now() + 40*time.Second)
	if got := e.transfers(); len(got) != 0 {
		t.Fatalf("Befehle %q für einen Offline-Spieler, erwartet keine", got)
	}
	e.ende(t, r)
}

func TestLanWeiterleiterFehlerHostetWeiter(t *testing.T) {
	e := newLanEnv(t, true, []string{"alex"}, errors.New("Port belegt"))
	r := e.start(t)
	e.drv.advanceTo(15 * time.Second)
	e.beitritt(t, "Alex", "127.0.0.1")
	e.drv.advanceTo(45 * time.Second)
	if n := e.starts.Load(); n != 1 {
		t.Fatalf("Weiterleiter %d-mal gestartet, erwartet 1", n)
	}
	if got := e.co.heartbeatLanAddrs(); len(got) == 0 || slices.ContainsFunc(got, func(a string) bool { return a != "" }) {
		t.Fatalf("lan_address %q, erwartet nie gesetzt", got)
	}
	if got := e.transfers(); len(got) != 0 {
		t.Fatalf("Befehle %q, erwartet keine", got)
	}
	e.ende(t, r)
}

func TestLanWeiterleiterZuBeimEnde(t *testing.T) {
	e := newLanEnv(t, true, nil, nil)
	r := e.start(t)
	e.drv.advanceTo(15 * time.Second)
	if n := e.closer.n.Load(); n != 0 {
		t.Fatalf("Weiterleiter vor dem Ende %d-mal geschlossen, erwartet 0", n)
	}
	e.ende(t, r)
	if n := e.closer.n.Load(); n != 1 {
		t.Fatalf("Weiterleiter %d-mal geschlossen, erwartet 1", n)
	}
}

// Während einer Übergabe gibt es keine LAN-Transfers. Der Beitritt läuft in
// einem einzigen Schleifenschritt mit gesetztem s.ho (danach wieder nil), so
// sieht der Rest der Sitzung keine halbe Übergabe.
func TestLanKeinTransferWaehrendUebergabe(t *testing.T) {
	e := newLanEnv(t, true, []string{"alex"}, nil)
	r := e.start(t)
	e.drv.advanceTo(15 * time.Second)
	s := e.sess.Load()
	e.drv.resync()
	s.post(func() {
		s.ho = &handover{}
		s.lanBeitritt("Alex", "127.0.0.1")
		s.ho = nil
	})
	e.drv.advanceTo(e.drv.now() + time.Second)
	if got := e.transfers(); len(got) != 0 {
		t.Fatalf("Befehle %q während der Übergabe, erwartet keine", got)
	}
	// Nach der Übergabe (gescheitert) wird der Name nachgeholt.
	e.drv.advanceTo(e.drv.now() + 15*time.Second)
	want := []string{"transfer 192.168.178.40 25565 Alex"}
	if got := e.transfers(); !slices.Equal(got, want) {
		t.Fatalf("Befehle %q nach der Übergabe, erwartet %q", got, want)
	}
	e.ende(t, r)
}
