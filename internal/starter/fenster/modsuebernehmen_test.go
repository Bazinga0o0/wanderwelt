package fenster

import (
	"testing"
	"time"

	"gioui.org/io/key"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Tests zur festen Leiste „Änderungen übernehmen“ (modsseite.go, uebernehmen):
// Sie gibt es nur, solange die Haken nicht dem entsprechen, was im Mods-Ordner
// ist. Nichts hier schreibt Dateien oder spricht mit dem Netz.

// allesInBetrieb: jeder wählbare, empfohlene Eintrag ist eine eigene Datei, an,
// und der Haken stimmt (nichts zu übernehmen).
func allesInBetrieb(m *fensterapi.ClientMods) {
	for i := range m.Eintraege {
		e := &m.Eintraege[i]
		if e.Voreinstellung && e.Waehlbar {
			e.Status, e.An, e.Haken, e.Ausstehend = fensterapi.ClientModEigen, true, true, ""
		} else if e.Waehlbar {
			e.Haken = false
			e.Status, e.An = fensterapi.ClientModNichtInstalliert, false
		}
	}
}

func neueAnsicht(m *fensterapi.ClientMods) *modsAnsicht {
	v := &modsAnsicht{}
	for _, e := range m.Eintraege {
		v.schalterFuer(e.ID).Value = e.Haken
	}
	return v
}

func TestModsOffen(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	for _, c := range []struct {
		name string
		mut  func(m *fensterapi.ClientMods, v *modsAnsicht)
		want int
	}{
		{"alles stimmt", func(*fensterapi.ClientMods, *modsAnsicht) {}, 0},
		{"Haken an, aber nicht installiert", func(m *fensterapi.ClientMods, v *modsAnsicht) {
			eintragMit(m, "iris", func(e *fensterapi.ClientModEintrag) { e.Waehlbar = true })
			v.schalterFuer("iris").Value = true
		}, 1},
		{"Haken weg, eigene Datei ist noch an", func(m *fensterapi.ClientMods, v *modsAnsicht) {
			v.schalterFuer("sodium").Value = false
		}, 1}, // sodium: Wunsch weicht ab; Nvidium und Iris brauchen es nicht (nicht gewählt)
		{"Update verfügbar bleibt offen", func(m *fensterapi.ClientMods, v *modsAnsicht) {
			eintragMit(m, "sodium", func(e *fensterapi.ClientModEintrag) { e.Status = fensterapi.ClientModUpdate })
		}, 1},
		{"abgewaehlt und gespeichert, Datei aber noch an", func(m *fensterapi.ClientMods, v *modsAnsicht) {
			// Haken und Wunsch stimmen überein (aus), die eigene Datei liegt trotzdem aktiv im Ordner.
			// Nvidium (braucht Sodium) ist dafür abgewählt und nicht installiert.
			eintragMit(m, "sodium", func(e *fensterapi.ClientModEintrag) { e.Haken = false })
			eintragMit(m, "nvidium", func(e *fensterapi.ClientModEintrag) {
				e.Haken = false
				e.Status, e.An = fensterapi.ClientModNichtInstalliert, false
			})
			v.schalterFuer("sodium").Value = false
			v.schalterFuer("nvidium").Value = false
		}, 1},
		{"gebraucht, aber nicht installiert", func(m *fensterapi.ClientMods, v *modsAnsicht) {
			// Nvidium gewählt und nicht installiert; es braucht Sodium (gewählt, in Betrieb).
			eintragMit(m, "nvidium", func(e *fensterapi.ClientModEintrag) {
				e.Waehlbar, e.Haken = true, true
				e.Status, e.An = fensterapi.ClientModNichtInstalliert, false
			})
			v.schalterFuer("nvidium").Value = true
		}, 1},
		{"Abhängigkeit fehlt, obwohl ohne eigenen Haken", func(m *fensterapi.ClientMods, v *modsAnsicht) {
			eintragMit(m, "sodium", func(e *fensterapi.ClientModEintrag) {
				e.Haken = false
				e.Status, e.An = fensterapi.ClientModNichtInstalliert, false
			})
			v.schalterFuer("sodium").Value = false
			eintragMit(m, "nvidium", func(e *fensterapi.ClientModEintrag) {
				e.Waehlbar, e.Haken = true, true
				e.Status, e.An = fensterapi.ClientModEigen, true
			})
			v.schalterFuer("nvidium").Value = true
		}, 1}, // sodium: gebraucht, nicht installiert
		{"ausstehende Änderung zählt nicht", func(m *fensterapi.ClientMods, v *modsAnsicht) {
			eintragMit(m, "iris", func(e *fensterapi.ClientModEintrag) {
				e.Waehlbar, e.Ausstehend = true, "einschalten"
			})
			v.schalterFuer("iris").Value = true
			eintragMit(m, "iris", func(e *fensterapi.ClientModEintrag) { e.Haken = true })
		}, 0},
		{"nicht wählbar zählt nicht", func(m *fensterapi.ClientMods, v *modsAnsicht) {
			eintragMit(m, "nvidium", func(e *fensterapi.ClientModEintrag) {
				e.Waehlbar, e.Status, e.An = false, fensterapi.ClientModNichtInstalliert, false
			})
		}, 0},
		{"noch nicht gelesen", func(m *fensterapi.ClientMods, v *modsAnsicht) {
			v.schalterFuer("sodium").Value = false
			m.Gelesen = false
		}, 0},
	} {
		m := beispielModsAnsicht(jetzt)
		allesInBetrieb(m)
		v := neueAnsicht(m)
		c.mut(m, v)
		if got := v.anzahlOffen(m); got != c.want {
			t.Errorf("%s: anzahlOffen = %d, want %d", c.name, got, c.want)
		}
	}
	if (&modsAnsicht{}).anzahlOffen(nil) != 0 {
		t.Error("ohne Auswertung nichts offen")
	}
}

// Die Leiste ist nur da, solange etwas offen ist: Ihr Knopf ist dann per
// Tastatur erreichbar, sonst nicht. Ein Haken, der den Stand ändert, holt sie
// hervor; legt man ihn zurück, verschwindet sie wieder.
func TestModsLeisteNurBeiAbweichung(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	m := beispielModsAnsicht(jetzt)
	allesInBetrieb(m)
	b := neuerModsTest(t, m, nil)
	erreichbar := func() bool {
		b.bild()
		for range 60 {
			b.r.MoveFocus(key.FocusForward)
			b.bild()
			if b.r.Source().Focused(&b.mod.pruefen) {
				return true
			}
		}
		return false
	}
	if erreichbar() {
		t.Fatal("Knopf „Änderungen übernehmen“ ohne Abweichung")
	}
	b.mod.schalterFuer("sodium").Value = false
	if !erreichbar() {
		t.Fatal("Knopf fehlt trotz Abweichung (Sodium abgewählt, Datei noch an)")
	}
	b.mod.schalterFuer("sodium").Value = true
	if erreichbar() {
		t.Fatal("Knopf bleibt, obwohl der Haken zurückgelegt ist")
	}
}

// Der Knopf ist gesperrt, solange eine Änderung läuft; die Haken auch.
func TestModsLeisteGesperrtBeiLaufenderAenderung(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	m := beispielModsAnsicht(jetzt)
	allesInBetrieb(m)
	b := neuerModsTest(t, m, func(l *fensterapi.ClientMods) { l.Aktion.Laeuft = true })
	b.mod.schalterFuer("sodium").Value = false
	b.mod.pruefen.Click()
	b.bild()
	if got := b.q.planAnfragen(); len(got) != 0 {
		t.Fatalf("Plan trotz laufender Änderung geholt: %v", got)
	}
}
