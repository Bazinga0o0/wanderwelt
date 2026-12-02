package fenster

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/op"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Tests zum Reiter „Mods“ (modsseite.go) und zum Zahnrad (zahnrad.go):
// Punkt am Reiter, Einrückung der Fernsicht unter Distant Horizons, Kopplung
// der Haken. Nichts hier schreibt Dateien oder spricht mit dem Netz.

func eintragMit(m *fensterapi.ClientMods, id string, f func(*fensterapi.ClientModEintrag)) {
	for i := range m.Eintraege {
		if m.Eintraege[i].ID == id {
			f(&m.Eintraege[i])
		}
	}
}

// Der Punkt erscheint, solange etwas Empfohlenes, Gewähltes nicht in Betrieb
// ist; wer es abgewählt hat, wer es benutzt oder was nicht wählbar ist, löst
// ihn nicht aus.
func TestModsUnbenutzt(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	alles := func(m *fensterapi.ClientMods) {
		for i := range m.Eintraege {
			e := &m.Eintraege[i]
			if e.Voreinstellung {
				e.Waehlbar, e.Haken, e.Status, e.An = true, true, fensterapi.ClientModEigen, true
			}
		}
	}
	for _, c := range []struct {
		name string
		mut  func(*fensterapi.ClientMods)
		want bool
	}{
		{"alles in Betrieb", alles, false},
		{"Distant Horizons fehlt", func(m *fensterapi.ClientMods) {
			alles(m)
			eintragMit(m, "distanthorizons", func(e *fensterapi.ClientModEintrag) { e.Status, e.An = fensterapi.ClientModNichtInstalliert, false })
		}, true},
		{"Fernsicht fehlt", func(m *fensterapi.ClientMods) {
			alles(m)
			eintragMit(m, "lodsync", func(e *fensterapi.ClientModEintrag) { e.Status, e.An = fensterapi.ClientModNichtInstalliert, false })
		}, true},
		{"ausgeschaltete eigene Datei", func(m *fensterapi.ClientMods) {
			alles(m)
			eintragMit(m, "sodium", func(e *fensterapi.ClientModEintrag) { e.An = false })
		}, true},
		{"bewusst abgewählt und angewendet", func(m *fensterapi.ClientMods) {
			alles(m)
			eintragMit(m, "distanthorizons", func(e *fensterapi.ClientModEintrag) {
				e.Status, e.An, e.Haken = fensterapi.ClientModNichtInstalliert, false, false
			})
			eintragMit(m, "lodsync", func(e *fensterapi.ClientModEintrag) {
				e.Status, e.An, e.Haken = fensterapi.ClientModNichtInstalliert, false, false
			})
		}, false},
		{"nicht wählbar (keine NVIDIA-Karte)", func(m *fensterapi.ClientMods) {
			alles(m)
			eintragMit(m, "nvidium", func(e *fensterapi.ClientModEintrag) {
				e.Status, e.An, e.Waehlbar = fensterapi.ClientModNichtInstalliert, false, false
			})
		}, false},
		{"Datei des Nutzers (mitgenutzt)", func(m *fensterapi.ClientMods) {
			alles(m)
			eintragMit(m, "distanthorizons", func(e *fensterapi.ClientModEintrag) { e.Status = fensterapi.ClientModMitgenutzt })
		}, false},
		{"nicht empfohlen (Iris)", func(m *fensterapi.ClientMods) {
			alles(m)
			eintragMit(m, "iris", func(e *fensterapi.ClientModEintrag) {
				e.Voreinstellung, e.Waehlbar, e.Haken, e.Status = false, true, true, fensterapi.ClientModNichtInstalliert
			})
		}, false},
		{"noch nicht gelesen", func(m *fensterapi.ClientMods) { m.Gelesen = false }, false},
	} {
		m := beispielModsAnsicht(jetzt)
		c.mut(m)
		if got := modsUnbenutzt(m); got != c.want {
			t.Errorf("%s: modsUnbenutzt = %v, want %v", c.name, got, c.want)
		}
	}
	if modsUnbenutzt(nil) {
		t.Error("ohne Auswertung kein Punkt")
	}
}

// Der Punkt hängt am Reiter „Mods“, nur solange er nicht offen ist, und
// erscheint auf nichts anderem.
func TestPunktAmModsReiter(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	m := beispielModsAnsicht(jetzt) // Nvidium empfohlen, aber nicht installiert
	b := neuerModsTest(t, m, nil)
	b.u.reiter = reiterStart
	b.u.modsStand = m
	z := b.u.d.s.z
	if !b.u.punktAmReiter(reiterMods, z) {
		t.Error("kein Punkt am Reiter „Mods“, obwohl Nvidium fehlt")
	}
	for _, r := range []reiter{reiterStart, reiterWelt, reiterLog, reiterClient} {
		if b.u.punktAmReiter(r, z) {
			t.Errorf("Punkt am Reiter %q", reiterNamen[r])
		}
	}
	b.u.reiter = reiterMods
	if b.u.punktAmReiter(reiterMods, z) {
		t.Error("Punkt am offenen Reiter „Mods“")
	}
	b.u.reiter = reiterStart
	b.u.modsStand = nil
	if b.u.punktAmReiter(reiterMods, z) {
		t.Error("Punkt ohne Auswertung")
	}
}

// Die Fernsicht steht eingerückt direkt unter Distant Horizons und nicht in
// ihrer eigenen Kategorie; fehlt Distant Horizons im Katalog, bleibt sie in
// ihrer Kategorie.
func TestModsGruppenFernsichtUnterDH(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	ids := func(g modsGruppe) string {
		var s []string
		for _, e := range g.eintraege {
			s = append(s, e.ID)
		}
		return strings.Join(s, ",")
	}
	gr := modsGruppen(beispielModsAnsicht(jetzt).Eintraege)
	var kern *modsGruppe
	for i := range gr {
		if gr[i].name == "KERN" {
			kern = &gr[i]
		}
		if gr[i].name == "WANDERWELT" {
			t.Error("Kategorie WANDERWELT sollte leer sein: lodsync steht unter Distant Horizons")
		}
	}
	if kern == nil || ids(*kern) != "fabric-api,sodium,distanthorizons,lodsync" {
		t.Fatalf("KERN: %v", kern)
	}
	if !kern.unter["lodsync"] || kern.unter["distanthorizons"] {
		t.Errorf("Einrückung: %v", kern.unter)
	}

	m := beispielModsAnsicht(jetzt)
	var ohne []fensterapi.ClientModEintrag
	for _, e := range m.Eintraege {
		if e.ID != "distanthorizons" {
			ohne = append(ohne, e)
		}
	}
	found := false
	for _, g := range modsGruppen(ohne) {
		if g.name == "WANDERWELT" && ids(g) == "lodsync" && len(g.unter) == 0 {
			found = true
		}
	}
	if !found {
		t.Error("ohne Distant Horizons gehört lodsync wieder in WANDERWELT")
	}
}

// Schaltet man Distant Horizons an, geht die Fernsicht mit an; ab geht sie
// mit aus; sie lässt sich danach einzeln abwählen. Ein nicht wählbares
// Unter-Element bleibt unberührt.
func TestModsKopplungFernsicht(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	m := beispielModsAnsicht(jetzt)
	eintragMit(m, "distanthorizons", func(e *fensterapi.ClientModEintrag) {
		e.Status, e.An, e.Haken, e.StatusText = fensterapi.ClientModNichtInstalliert, false, false, "Nicht installiert"
	})
	eintragMit(m, "lodsync", func(e *fensterapi.ClientModEintrag) {
		e.Waehlbar, e.Status, e.StatusText, e.Haken, e.AbhaengigVon = true, fensterapi.ClientModNichtInstalliert, "Nicht installiert", false, []string{"fabric-api", "distanthorizons"}
	})
	b := neuerModsTest(t, m, nil)
	dh, ls := b.mod.schalterFuer("distanthorizons"), b.mod.schalterFuer("lodsync")
	if dh.Value || ls.Value {
		t.Fatalf("Ausgangslage: DH %v, lodsync %v", dh.Value, ls.Value)
	}
	if !b.klickFokus(dh) || !dh.Value || !ls.Value {
		t.Fatalf("DH an: DH %v, lodsync %v; die Fernsicht soll mit angehen", dh.Value, ls.Value)
	}
	if !b.klickFokus(ls) || !dh.Value || ls.Value {
		t.Fatalf("lodsync einzeln ab: DH %v, lodsync %v", dh.Value, ls.Value)
	}
	if !b.klickFokus(ls) || !ls.Value {
		t.Fatal("lodsync wieder an")
	}
	if !b.klickFokus(dh) || dh.Value || ls.Value {
		t.Fatalf("DH aus: DH %v, lodsync %v; die Fernsicht soll mit ausgehen", dh.Value, ls.Value)
	}
	// Plan fragt nach genau der Auswahl (keine Haken im Hintergrund).
	if got := b.mod.gewaehlt(m, ""); strings.Contains(strings.Join(got, ","), "lodsync") {
		t.Errorf("Auswahl %v", got)
	}

	// Nicht wählbar: bleibt unberührt.
	m2 := beispielModsAnsicht(jetzt)
	eintragMit(m2, "distanthorizons", func(e *fensterapi.ClientModEintrag) {
		e.Haken = false
		e.Status, e.An = fensterapi.ClientModNichtInstalliert, false
	})
	b2 := neuerModsTest(t, m2, nil) // lodsync: nicht verfügbar
	if !b2.klickFokus(b2.mod.schalterFuer("distanthorizons")) || b2.mod.schalterFuer("lodsync").Value {
		t.Error("nicht wählbare Fernsicht wurde mitgeschaltet")
	}
}

// Gesperrt (Änderung läuft): Klicks auf den Schalter ändern auch die
// gekoppelten Haken nicht.
func TestModsKopplungGesperrt(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	m := beispielModsAnsicht(jetzt)
	eintragMit(m, "distanthorizons", func(e *fensterapi.ClientModEintrag) { e.Haken = false })
	eintragMit(m, "lodsync", func(e *fensterapi.ClientModEintrag) {
		e.Waehlbar, e.Status, e.Haken = true, fensterapi.ClientModNichtInstalliert, false
	})
	b := neuerModsTest(t, m, func(l *fensterapi.ClientMods) { l.Aktion.Laeuft = true })
	b.klickFokus(b.mod.schalterFuer("distanthorizons"))
	if b.mod.schalterFuer("distanthorizons").Value || b.mod.schalterFuer("lodsync").Value {
		t.Error("gesperrte Schalter haben sich geändert")
	}
}

// Das Zahnrad öffnet die Einstellungen (zuletzt gewählter Unterreiter) und
// ist nur mit Verbindung sichtbar; es zeichnet in jeder Breite ohne Überlauf.
func TestZahnradOeffnetEinstellungen(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	z := beispielZustand(jetzt, false, false)
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z}, reiterStart)
	b.bild()
	b.u.rubrikTabs[rubrikEinstellungen].Click()
	b.bild()
	if b.u.reiter != reiterHost {
		t.Fatalf("Reiter %q nach dem Klick aufs Zahnrad", reiterNamen[b.u.reiter])
	}
	b.u.tabs[reiterClient].Click()
	b.bild()
	b.u.tabs[reiterLog].Click()
	b.bild()
	b.u.rubrikTabs[rubrikEinstellungen].Click()
	b.bild()
	if b.u.reiter != reiterClient {
		t.Fatalf("Reiter %q, erwartet der zuletzt gewählte Unterreiter „Client“", reiterNamen[b.u.reiter])
	}
	for _, breite := range []int{260, 400, 900} {
		var ops op.Ops
		gtx := testKontext(&ops, image.Pt(breite, 200), 1, jetzt)
		if d := b.u.einstellungenKnopf(gtx); d.Size.X <= 0 || d.Size.X > breite || d.Size.Y <= 0 {
			t.Errorf("Zahnrad bei %d px Breite: %v", breite, d.Size)
		}
	}
}
