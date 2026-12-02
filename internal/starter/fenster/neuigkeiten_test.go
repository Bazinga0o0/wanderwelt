package fenster

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/op"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/changelog"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

func testListe() []changelog.Version {
	e := []changelog.Eintrag{{Art: changelog.Neu, Text: "x"}}
	return []changelog.Version{{Nummer: "0.2.0", Eintraege: e}, {Nummer: "0.1.11", Eintraege: e}, {Nummer: "0.1.10", Eintraege: e}}
}

// „Gibt es Neues, das ich nicht gesehen habe?“ Maßgeblich ist die neueste
// Version der Liste, die nicht jünger ist als die laufende.
func TestNeuigkeitenUngesehen(t *testing.T) {
	for _, c := range []struct {
		name, laufend, gesehen string
		want                   bool
	}{
		{"nie gesehen", "0.1.11", "", true},
		{"nach dem Update", "0.1.11", "0.1.10", true},
		{"gesehen", "0.1.11", "0.1.11", false},
		{"schon weiter gesehen", "0.1.11", "0.2.0", false},
		{"zehn nach neun", "0.1.10", "0.1.9", true},
		{"Eintrag kennt die Liste nicht, Vorgänger gesehen", "0.1.12", "0.1.11", false},
		{"Eintrag kennt die Liste nicht, Vorgänger nicht gesehen", "0.1.12", "0.1.10", true},
		{"neuere Einträge in der Liste zählen nicht", "0.1.10", "0.1.10", false},
		{"Entwicklungsversion", "dev", "", false},
		{"Commit-Kurzform", "5963b1b", "", false},
		{"unbekannte Version", "", "", false},
		{"kaputter Gesehen-Wert", "0.1.11", "quatsch", true},
		{"älter als alles", "0.0.1", "", false},
	} {
		if got := neuigkeitenUngesehen(testListe(), c.laufend, c.gesehen); got != c.want {
			t.Errorf("%s: neuigkeitenUngesehen(%q, %q) = %v, want %v", c.name, c.laufend, c.gesehen, got, c.want)
		}
	}
	if neuigkeitenUngesehen(nil, "0.1.11", "") {
		t.Error("ohne Liste gibt es nichts Neues")
	}
}

func TestNeuigkeitenGesehenWert(t *testing.T) {
	for _, c := range []struct{ instanz, lokal, want string }{
		{"", "", ""},
		{"0.1.10", "", "0.1.10"},
		{"", "0.1.11", "0.1.11"},
		{"0.1.10", "0.1.11", "0.1.11"},
		{"0.1.11", "0.1.10", "0.1.11"},
		{"0.1.9", "0.1.10", "0.1.10"},
		{"0.1.11", "quatsch", "0.1.11"},
	} {
		if got := neuigkeitenGesehenWert(c.instanz, c.lokal); got != c.want {
			t.Errorf("neuigkeitenGesehenWert(%q, %q) = %q, want %q", c.instanz, c.lokal, got, c.want)
		}
	}
}

func neuigkeitenTest(t *testing.T, version, gesehen string, r reiter) *bedienTest {
	t.Helper()
	z := beispielZustand(time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local), true, true)
	z.Version, z.NeuigkeitenGesehen = version, gesehen
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z}, r)
	b.bild()
	return b
}

// Nach einem Update zeigt der Reiter einen Punkt, bis er einmal geöffnet
// wurde; das Öffnen meldet der Instanz genau einmal die laufende Version.
func TestNeuigkeitenPunktUndGesehen(t *testing.T) {
	b := neuigkeitenTest(t, "0.1.11", "0.1.10", reiterStart)
	if !b.u.punktAmReiter(reiterNeuigkeiten, b.u.d.s.z) {
		t.Fatal("kein Punkt nach dem Update")
	}
	if b.u.punktAmReiter(reiterStart, b.u.d.s.z) || b.u.punktAmReiter(reiterLog, b.u.d.s.z) {
		t.Error("Punkt an einem anderen Reiter")
	}
	if got := b.q.liste(); len(got) != 0 {
		t.Fatalf("Aktionen vor dem Öffnen: %q", got)
	}
	b.u.tabs[reiterNeuigkeiten].Click()
	b.bild()
	if b.u.reiter != reiterNeuigkeiten {
		t.Fatalf("Reiter %v nach Klick", b.u.reiter)
	}
	for range 3 { // mehrere Bilder: nur eine Aktion
		b.bild()
	}
	if got := b.warte(1); len(got) != 1 || got[0] != `neuigkeiten {"version":"0.1.11"}` {
		t.Fatalf("Aktionen: %q", got)
	}
	// Wieder weg vom Reiter: Der Punkt bleibt weg, auch bevor die Instanz
	// den neuen Wert im Zustand meldet.
	b.u.tabs[reiterStart].Click()
	b.bild()
	if b.u.punktAmReiter(reiterNeuigkeiten, b.u.d.s.z) {
		t.Error("Punkt nach dem Öffnen noch da")
	}
	// Ein neues Fenster erfährt es von der Instanz.
	z := *b.u.d.s.z
	z.NeuigkeitenGesehen = "0.1.11"
	b2 := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: &z}, reiterNeuigkeiten)
	b2.bild()
	if got := b2.q.liste(); len(got) != 0 {
		t.Errorf("schon Gesehenes wird erneut gemeldet: %q", got)
	}
}

func TestNeuigkeitenOhnePunktBeiGesehenOderDev(t *testing.T) {
	for _, c := range []struct{ version, gesehen string }{{"0.1.11", "0.1.11"}, {"dev", ""}, {"5963b1b", ""}, {"", ""}} {
		b := neuigkeitenTest(t, c.version, c.gesehen, reiterStart)
		b.u.d.eigeneVersion = "" // Fenster ohne eigene Version
		if b.u.punktAmReiter(reiterNeuigkeiten, b.u.d.s.z) {
			t.Errorf("Version %q, gesehen %q: Punkt", c.version, c.gesehen)
		}
		b.u.tabs[reiterNeuigkeiten].Click()
		b.bild()
		b.bild()
		if got := b.q.liste(); len(got) != 0 {
			t.Errorf("Version %q, gesehen %q: Aktionen %q", c.version, c.gesehen, got)
		}
	}
}

// Ohne Version der Instanz gilt die des Fensters.
func TestNeuigkeitenVersionDesFensters(t *testing.T) {
	b := neuigkeitenTest(t, "", "", reiterStart)
	b.u.d.eigeneVersion = "0.1.11"
	if !b.u.punktAmReiter(reiterNeuigkeiten, b.u.d.s.z) {
		t.Error("kein Punkt mit der Version des Fensters")
	}
}

// Fokus: Der Reiter gehört zur Tab-Folge und lässt sich mit der Tastatur
// öffnen, wie die anderen.
func TestNeuigkeitenTabFolge(t *testing.T) {
	b := neuigkeitenTest(t, "0.1.11", "", reiterStart)
	// Admin ohne Karte: Start, Welt, Entdecken, Statistik, Log, dann „Neuigkeiten“
	// als sechster Eintrag der Hauptleiste.
	for range 6 {
		b.r.MoveFocus(key.FocusForward)
	}
	if !b.r.Source().Focused(&b.u.tabs[reiterNeuigkeiten]) {
		t.Fatal("Fokus nach 6× Tab nicht auf „Neuigkeiten“")
	}
	b.r.ClickFocus()
	b.bild()
	if b.u.reiter != reiterNeuigkeiten {
		t.Errorf("Reiter nach Tastatur-Klick: %v", b.u.reiter)
	}
}

// Die Ansicht zeigt alle Versionen mit Nummer und Datum, die laufende als
// „installiert“, neuere als „neu seit deiner Version“.
func TestNeuigkeitenAnzeigeMarken(t *testing.T) {
	vs := changelog.Eingebaut()
	if len(vs) < 3 {
		t.Fatal("Changelog zu kurz für den Test")
	}
	for _, c := range []struct {
		laufend string
		lagen   map[string]versionsLage
		bekannt bool
	}{
		{"0.1.10", map[string]versionsLage{"0.1.11": lageNeuer, "0.1.10": lageInstalliert, "0.1.9": lageAlt}, true},
		{"0.1.11", map[string]versionsLage{"0.1.11": lageInstalliert, "0.1.10": lageAlt}, true},
		{"dev", map[string]versionsLage{"0.1.11": lageAlt}, false},
	} {
		for nummer, want := range c.lagen {
			got, bekannt := versionsLageVon(nummer, c.laufend)
			if got != want || bekannt != c.bekannt {
				t.Errorf("laufend %s, Version %s: %v/%v, want %v/%v", c.laufend, nummer, got, bekannt, want, c.bekannt)
			}
		}
	}
}

// Auch mit leerem Changelog und in der kleinsten Fenstergröße bleibt das
// Layout heil.
func TestNeuigkeitenLayoutGroessen(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	var ops op.Ops
	for _, dunkel := range []bool{false, true} {
		for _, sz := range []image.Point{{720, 520}, {900, 620}, {1400, 900}} {
			z := beispielZustand(jetzt, true, true)
			z.Version = "0.1.10"
			u := testOberflaeche(t, dunkel, ansicht{s: schnappschuss{verb: verbunden, runde: 1, z: z}, reiter: reiterNeuigkeiten}, jetzt)
			for range 2 {
				if d := u.layout(testKontext(&ops, sz, 1, jetzt)); d.Size != sz {
					t.Fatalf("Größe %v, want %v", d.Size, sz)
				}
			}
		}
	}
}

// Die Leisten passen auch in der Mindestbreite (720 dp): die Hauptleiste
// eines Admins mit Karte und Punkt am Reiter „Neuigkeiten“ (die breiteste
// Zusammenstellung) und jede Unterleiste. Wächst eine Leiste darüber hinaus,
// wird sie abgeschnitten; der Test hält das fest.
func TestReiterLeisteBreiten(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	const (
		standard = 900 - leistenRand - 20 // Fensterbreite minus Rand links und rechts im Kopf
		minimal  = 720 - leistenRand - 20
	)
	messen := func(z *fensterapi.Zustand, admin bool, r reiter, unter bool) int {
		t.Helper()
		u := testOberflaeche(t, false, ansicht{s: schnappschuss{verb: verbunden, runde: 1, z: z}, reiter: r}, jetzt)
		var ops op.Ops
		gtx := testKontext(&ops, image.Pt(10000, 100), 1, jetzt)
		gtx.Constraints.Min = image.Point{}
		if unter {
			k, _ := rubrikVon(r)
			return u.unterLeisteInhalt(gtx, k, admin, z).Size.X
		}
		return u.reiterLeiste(gtx, admin, z).Size.X
	}
	for _, c := range []struct {
		name  string
		admin bool
		karte bool
	}{
		{"Mitglied ohne Karte", false, false},
		{"Mitglied mit Karte", false, true},
		{"Admin ohne Karte", true, false},
		{"Admin mit Karte", true, true},
	} {
		z := karteZustand(jetzt, c.admin)
		if !c.karte {
			z.Status.Worlds[0].Karte = nil
		}
		z.Version = "0.1.10" // mit Punkt am Reiter „Neuigkeiten“
		if got := messen(z, c.admin, reiterStart, false); got > minimal {
			t.Errorf("%s: Hauptleiste %d dp breit, verfügbar %d dp (Mindestbreite)", c.name, got, minimal)
		} else {
			t.Logf("%s: Hauptleiste %d dp (verfügbar %d dp in der Mindestbreite, %d dp im Standardfenster)", c.name, got, minimal, standard)
		}
	}
	z := karteZustand(jetzt, true)
	for _, r := range []reiter{reiterHost, reiterMitglieder} {
		k, _ := rubrikVon(r)
		if got := messen(z, true, r, true); got > minimal {
			t.Errorf("Unterleiste %s: %d dp breit, verfügbar %d dp", rubrikNamen[k], got, minimal)
		} else {
			t.Logf("Unterleiste %s: %d dp (verfügbar %d dp)", rubrikNamen[k], got, minimal)
		}
	}
	for r := range anzahlReiter {
		if strings.TrimSpace(reiterNamen[r]) == "" {
			t.Errorf("Reiter %d ohne Namen", r)
		}
	}
}
