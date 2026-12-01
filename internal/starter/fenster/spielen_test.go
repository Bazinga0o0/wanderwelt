package fenster

import (
	"testing"
	"time"

	"gioui.org/io/key"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Beschriftung und Sperre des Knopfs auf der Karte „HOST“ je Status: Hostet
// niemand, heißt er „Hosten starten“; hostet jemand, „Mitspielen“. Die Sperre
// bei laufender Aktion bleibt wie bisher.
func TestSpielenKnopfBeschriftungUndSperre(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	niemand := func() *fensterapi.Zustand { return beispielZustand(jetzt, false, false) }
	jemand := func() *fensterapi.Zustand {
		z := beispielZustand(jetzt, false, true)
		z.Phase = "Bereit" // hostet ein anderer, dieser PC spielt (noch) nicht mit
		return z
	}
	cases := []struct {
		name     string
		z        func() *fensterapi.Zustand
		mod      func(z *fensterapi.Zustand)
		wartet   bool
		label    string
		klickbar bool
	}{
		{"niemand hostet", niemand, nil, false, "Hosten starten", true},
		{"niemand hostet, Anfrage läuft", niemand, nil, true, "Hosten starten", false},
		{"niemand hostet, andere Aktion", niemand, func(z *fensterapi.Zustand) { z.Busy = "Welt übernehmen" }, false, "Hosten starten", false},
		{"Status noch unbekannt", niemand, func(z *fensterapi.Zustand) { z.Status = nil }, false, "Hosten starten", true},
		{"jemand hostet", jemand, nil, false, "Mitspielen", true},
		{"jemand hostet, Anfrage läuft", jemand, nil, true, "Mitspielen", false},
		{"jemand hostet, andere Aktion", jemand, func(z *fensterapi.Zustand) { z.Busy = "Welt übernehmen" }, false, "Mitspielen", false},
		{"Bewerbung nach Wartung", niemand, func(z *fensterapi.Zustand) { z.Busy = fensterapi.FortsetzenBusy }, false, "Hosten starten", true},
	}
	for _, c := range cases {
		z := c.z()
		if c.mod != nil {
			c.mod(z)
		}
		label, frei := spielenKnopf(z, c.wartet)
		if label != c.label || frei != c.klickbar {
			t.Errorf("%s: %q klickbar=%v, erwartet %q klickbar=%v", c.name, label, frei, c.label, c.klickbar)
		}
	}
}

// Der Klick schickt in beiden Fällen dieselbe Aktion „play“ – auch wenn
// zwischen Statusabfrage und Klick jemand anderes zum Host wurde (der
// Koordinator macht daraus ein Mitspielen, das Fenster kennt keinen Fehler).
func TestSpielenKnopfKlickSchicktPlay(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	for _, host := range []bool{false, true} {
		z := beispielZustand(jetzt, false, host)
		z.Phase = "Bereit"
		b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z}, reiterStart)
		b.bild()
		b.u.start.spielen.Click()
		b.bild()
		if got := b.warte(1); len(got) != 1 || got[0] != "play null" {
			t.Errorf("Host %v: Aktionen %q, erwartet play", host, got)
		}
	}
}

// Die Einstellung „Minecraft-Launcher beim Klick öffnen“ liegt auf dem Reiter
// Hosten neben „Mit Windows starten“: Standard an (Zustand ohne
// LauncherAus), ein Klick schickt die Aktion „launcher“ mit dem neuen Wert
// und springt danach nicht auf den alten Stand zurück.
func TestLauncherSchalter(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	z := beispielZustand(jetzt, false, false)
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z}, reiterHosten)
	b.bild()
	b.u.hosten.liste.Position.First = 1 // die Karte „Windows“ (die Liste zeichnet nur Sichtbares)
	b.bild()
	sw := &b.u.hosten.launcher
	if !sw.Value {
		t.Fatal("Standard: Schalter nicht an")
	}
	for i := 0; i < 80 && !b.r.Source().Focused(sw); i++ {
		b.r.MoveFocus(key.FocusForward)
	}
	if !b.r.Source().Focused(sw) {
		t.Fatal("Fokus erreicht den Schalter nicht")
	}
	b.r.ClickFocus()
	b.bild()
	got := b.warte(1)
	if len(got) != 1 || got[0] != `launcher {"an":false}` {
		t.Fatalf("Aktionen: %q", got)
	}
	for range 3 {
		b.bild() // der Zustand zeigt noch „an“
	}
	if b.u.hosten.launcher.Value {
		t.Error("Schalter sprang auf den alten Stand zurück")
	}

	// Zustand mit ausgeschalteter Einstellung: Schalter aus.
	aus := beispielZustand(jetzt, false, false)
	aus.LauncherAus = true
	b2 := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: aus}, reiterHosten)
	b2.bild()
	if b2.u.hosten.launcher.Value {
		t.Fatal("Zustand LauncherAus: Schalter an")
	}
}
