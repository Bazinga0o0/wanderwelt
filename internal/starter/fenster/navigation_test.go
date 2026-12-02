package fenster

import (
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/op"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

func namenDer(es []hauptEintrag) []string {
	var ns []string
	for _, e := range es {
		ns = append(ns, e.name())
	}
	return ns
}

// Die Hauptleiste je Rolle, mit und ohne Karte: Log und Neuigkeiten ganz
// links, Admin ganz rechts (nur für Admins), Karte nur mit Kartenstand;
// Einstellungen sind das Zahnrad im Kopf und kein Eintrag der Leiste;
// „Hosten“ gibt es nicht mehr.
func TestHauptleisteJeRolle(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	for _, c := range []struct {
		name  string
		admin bool
		karte bool
		want  []string
	}{
		{"Mitglied ohne Karte", false, false, []string{"Log", "Neuigkeiten", "Start", "Welt", "Mods", "Entdecken", "Statistik"}},
		{"Mitglied mit Karte", false, true, []string{"Log", "Neuigkeiten", "Start", "Welt", "Mods", "Entdecken", "Karte", "Statistik"}},
		{"Admin ohne Karte", true, false, []string{"Log", "Neuigkeiten", "Start", "Welt", "Mods", "Entdecken", "Statistik", "Admin"}},
		{"Admin mit Karte", true, true, []string{"Log", "Neuigkeiten", "Start", "Welt", "Mods", "Entdecken", "Karte", "Statistik", "Admin"}},
	} {
		z := karteZustand(jetzt, c.admin)
		if !c.karte {
			z.Status.Worlds[0].Karte = nil
		}
		if got := namenDer(hauptleisteFuer(c.admin, z)); !slices.Equal(got, c.want) {
			t.Errorf("%s: Hauptleiste %q, want %q", c.name, got, c.want)
		}
	}
	// Ohne Zustand (noch keine Verbindung): keine Karte, kein Admin.
	if got := namenDer(hauptleisteFuer(false, nil)); slices.Contains(got, "Karte") || slices.Contains(got, "Admin") {
		t.Errorf("ohne Zustand: %q", got)
	}
	for _, e := range hauptleiste {
		if e.name() == "Hosten" {
			t.Error("Reiter „Hosten“ gibt es nicht mehr")
		}
	}
}

// Die Unterreiter je Rubrik und Rolle; jedes Blatt steht in höchstens einer
// Rubrik, und jedes Blatt hat entweder einen Platz in der Hauptleiste oder
// in einer Rubrik.
func TestUnterreiterJeRolle(t *testing.T) {
	jetzt := time.Now()
	names := func(rs []reiter) []string {
		var ns []string
		for _, r := range rs {
			ns = append(ns, reiterNamen[r])
		}
		return ns
	}
	for _, admin := range []bool{true, false} {
		z := beispielZustand(jetzt, admin, true)
		if got, want := names(unterZulaessig(rubrikEinstellungen, admin, z)), []string{"Host", "Benachrichtigungen", "Client"}; !slices.Equal(got, want) {
			t.Errorf("admin=%v: Einstellungen %q, want %q", admin, got, want)
		}
		want := []string{"Mitglieder", "Zustand", "Server"}
		if !admin {
			want = nil
		}
		if got := names(unterZulaessig(rubrikAdmin, admin, z)); !slices.Equal(got, want) {
			t.Errorf("admin=%v: Admin %q, want %q", admin, got, want)
		}
	}
	vorkommen := map[reiter]int{}
	for _, e := range hauptleiste {
		if !e.istRubrik {
			vorkommen[e.blatt]++
		}
	}
	for k := range anzahlRubriken {
		for _, r := range rubrikBlaetter[k] {
			vorkommen[r]++
		}
	}
	for r := range anzahlReiter {
		if vorkommen[r] != 1 {
			t.Errorf("Reiter %q kommt %d× in der Navigation vor, want 1", reiterNamen[r], vorkommen[r])
		}
	}
}

// Ein Klick auf die Rubrik öffnet den Unterreiter, den der Nutzer dort zuletzt
// hatte (Standard: den ersten); Wechsel zwischen Unterreitern per Klick, und
// die Datenschicht kennt immer das Blatt.
func TestRubrikMerktUnterreiter(t *testing.T) {
	z := beispielZustand(time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local), true, false)
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z}, reiterStart)
	b.bild()
	gehe := func(klick interface{ Click() }, want reiter) {
		t.Helper()
		klick.Click()
		b.bild()
		if b.u.reiter != want {
			t.Fatalf("Reiter %q, want %q", reiterNamen[b.u.reiter], reiterNamen[want])
		}
		b.u.d.mu.Lock()
		dr := b.u.d.reiter
		b.u.d.mu.Unlock()
		if dr != want {
			t.Fatalf("Datenschicht kennt %q, want %q", reiterNamen[dr], reiterNamen[want])
		}
	}
	gehe(&b.u.rubrikTabs[rubrikEinstellungen], reiterHost) // Standard: der erste
	gehe(&b.u.tabs[reiterBenachrichtigungen], reiterBenachrichtigungen)
	gehe(&b.u.tabs[reiterClient], reiterClient)
	gehe(&b.u.rubrikTabs[rubrikAdmin], reiterMitglieder)
	gehe(&b.u.tabs[reiterServer], reiterServer)
	gehe(&b.u.tabs[reiterLog], reiterLog) // andere Rubrik verlassen
	gehe(&b.u.rubrikTabs[rubrikEinstellungen], reiterClient)
	gehe(&b.u.rubrikTabs[rubrikAdmin], reiterServer)
	gehe(&b.u.tabs[reiterZustand], reiterZustand)
	gehe(&b.u.rubrikTabs[rubrikEinstellungen], reiterClient)
	gehe(&b.u.rubrikTabs[rubrikAdmin], reiterZustand)
	// Ein Klick auf die offene Rubrik ändert nichts.
	gehe(&b.u.rubrikTabs[rubrikAdmin], reiterZustand)
}

// Die Unterleiste steht nur unter einer Rubrik; die Hauptleiste hebt die
// Rubrik des gewählten Unterreiters hervor.
func TestUnterleisteNurInRubrik(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	z := beispielZustand(jetzt, true, false)
	for r, want := range map[reiter]bool{reiterStart: false, reiterLog: false, reiterNeuigkeiten: false,
		reiterHost: true, reiterBenachrichtigungen: true, reiterClient: true,
		reiterMitglieder: true, reiterZustand: true, reiterServer: true} {
		u := testOberflaeche(t, false, ansicht{s: schnappschuss{verb: verbunden, runde: 1, z: z}, reiter: r}, jetzt)
		var ops op.Ops
		gtx := testKontext(&ops, image.Pt(900, 100), 1, jetzt)
		if got := u.unterLeiste(gtx, true, z).Size.Y > 0; got != want {
			t.Errorf("%q: Unterleiste sichtbar = %v, want %v", reiterNamen[r], got, want)
		}
	}
}

// Tastatur: Die Unterleiste folgt in der Tab-Folge auf die Hauptleiste und
// lässt sich wie diese mit Enter/Leertaste bedienen.
func TestUnterleisteTastatur(t *testing.T) {
	z := beispielZustand(time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local), true, false)
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z}, reiterHost)
	b.bild()
	// Zahnrad, Log, Neuigkeiten, Start, Welt, Mods, Entdecken, Statistik, Admin,
	// dann Host, Benachrichtigungen.
	for range 11 {
		b.r.MoveFocus(key.FocusForward)
	}
	if !b.r.Source().Focused(&b.u.tabs[reiterBenachrichtigungen]) {
		t.Fatal("Fokus nach 11× Tab nicht auf „Benachrichtigungen“")
	}
	b.r.ClickFocus()
	b.bild()
	if b.u.reiter != reiterBenachrichtigungen {
		t.Fatalf("Reiter nach Tastatur-Klick: %q", reiterNamen[b.u.reiter])
	}
	// Die Hauptleiste: Fokus auf „Admin“ (9. Tab) öffnet den Admin-Bereich.
	for range 2 { // „Host“, dann „Admin“
		b.r.MoveFocus(key.FocusBackward)
	}
	if !b.r.Source().Focused(&b.u.rubrikTabs[rubrikAdmin]) {
		t.Fatal("Fokus nicht auf „Admin“")
	}
	b.r.ClickFocus()
	b.bild()
	if b.u.reiter != reiterMitglieder {
		t.Fatalf("Reiter nach Klick auf „Admin“: %q", reiterNamen[b.u.reiter])
	}
}

// Ist der Nutzer plötzlich kein Admin mehr, fällt ein offener Admin-Unterreiter
// auf Start zurück; die Rubrik verschwindet aus der Hauptleiste. Kommt das
// Recht zurück, öffnet die Rubrik wieder den zuletzt gewählten Unterreiter.
func TestAdminWegfall(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	z := beispielZustand(jetzt, true, false)
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z, mitglieder: beispielMitglieder()}, reiterZustand)
	b.bild()
	if b.u.reiter != reiterZustand {
		t.Fatalf("Admin: Reiter %q", reiterNamen[b.u.reiter])
	}
	setze := func(zz *fensterapi.Zustand) {
		b.u.d.mu.Lock()
		b.u.d.s.z = zz
		b.u.d.mu.Unlock()
		b.bild()
	}
	keinAdmin := beispielZustand(jetzt, false, false)
	setze(keinAdmin)
	if b.u.reiter != reiterStart {
		t.Fatalf("nach Admin-Wegfall: Reiter %q, want Start", reiterNamen[b.u.reiter])
	}
	b.u.d.mu.Lock()
	dr := b.u.d.reiter
	b.u.d.mu.Unlock()
	if dr != reiterStart {
		t.Errorf("Datenschicht kennt %q (Abfragen des Admin-Reiters würden weiterlaufen)", reiterNamen[dr])
	}
	if got := namenDer(hauptleisteFuer(false, keinAdmin)); slices.Contains(got, "Admin") {
		t.Errorf("Hauptleiste ohne Admin: %q", got)
	}
	// Klick auf einen Admin-Reiter bleibt wirkungslos.
	b.u.rubrikTabs[rubrikAdmin].Click()
	b.u.tabs[reiterServer].Click()
	b.bild()
	if b.u.reiter != reiterStart {
		t.Errorf("Klick ohne Admin-Recht: Reiter %q", reiterNamen[b.u.reiter])
	}
	setze(z)
	b.u.rubrikTabs[rubrikAdmin].Click()
	b.bild()
	if b.u.reiter != reiterZustand {
		t.Errorf("Admin wieder da: Reiter %q, want Zustand (zuletzt gewählt)", reiterNamen[b.u.reiter])
	}
}

// Ungespeicherte Änderungen im Host-Formular gehen beim Wechsel zu einem
// anderen Unterreiter und zurück nicht verloren (die Formularzustände gehören
// der Ansicht, nicht der Sichtbarkeit); Speichern schickt dann das Formular.
func TestHostFormularBleibtBeiUnterreiterWechsel(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	z := beispielZustand(jetzt, true, false)
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z}, reiterHost)
	b.bild()
	basis := b.u.host.basis
	b.u.host.form.XmxMB = basis.XmxMB + 512
	b.u.host.form.ViewDistance = basis.ViewDistance + 2
	b.bild()
	for _, r := range []reiter{reiterBenachrichtigungen, reiterClient, reiterLog, reiterBenachrichtigungen} {
		b.u.tabs[r].Click()
		if r == reiterLog {
			b.u.tabs[reiterLog].Click()
		}
		for range 3 {
			b.bild() // mehrere Bilder, auch mit neuen Zuständen der Instanz
		}
		if b.u.reiter != r {
			t.Fatalf("Reiter %q, want %q", reiterNamen[b.u.reiter], reiterNamen[r])
		}
	}
	b.u.rubrikTabs[rubrikEinstellungen].Click() // zuletzt: Benachrichtigungen
	b.bild()
	b.u.tabs[reiterHost].Click()
	b.bild()
	if b.u.reiter != reiterHost {
		t.Fatalf("Reiter %q", reiterNamen[b.u.reiter])
	}
	f := b.u.host.form
	if f.XmxMB != basis.XmxMB+512 || f.ViewDistance != basis.ViewDistance+2 || f == b.u.host.basis {
		t.Fatalf("Formular nach dem Wechsel verloren: %+v (Basis %+v)", f, b.u.host.basis)
	}
	b.u.host.speichern.Click()
	b.bild()
	got := b.warte(1)
	if len(got) != 1 || !strings.HasPrefix(got[0], "profil ") {
		t.Fatalf("Aktionen: %q", got)
	}
}

// Die Schalter der Benachrichtigungen und des Clients wirken auch, wenn der
// Nutzer zwischendurch auf einem anderen Unterreiter war; der Zustand der
// Instanz steht beim Zurückkommen richtig.
func TestSchalterNachUnterreiterWechsel(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	z := beispielZustand(jetzt, false, false)
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z}, reiterClient)
	b.bild()
	b.u.tabs[reiterBenachrichtigungen].Click()
	b.bild()
	b.u.tabs[reiterClient].Click()
	b.bild()
	if !b.u.client.launcher.Value {
		t.Error("Launcher-Schalter nach dem Wechsel nicht an (Standard)")
	}
	b.u.tabs[reiterBenachrichtigungen].Click()
	b.bild()
	if b.u.benach.benach["spieler"] == nil {
		t.Error("Schalter der Benachrichtigungen fehlen")
	}
}

// wanderwelt://beitreten springt zu Entdecken, auch aus einem Unterreiter, und
// die Rubrik merkt sich ihren Unterreiter trotzdem.
func TestSprungZuEntdeckenAusUnterreiter(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	z := beispielZustand(jetzt, true, true)
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z}, reiterClient)
	b.bild()
	z2 := *z
	z2.ZeigeEntdecken = true
	b.u.d.mu.Lock()
	b.u.d.s.z = &z2
	b.u.d.mu.Unlock()
	b.bild()
	if b.u.reiter != reiterEntdecken {
		t.Fatalf("Reiter %q, want Entdecken", reiterNamen[b.u.reiter])
	}
	b.u.rubrikTabs[rubrikEinstellungen].Click()
	b.bild()
	if b.u.reiter != reiterClient {
		t.Errorf("Rubrik Einstellungen öffnet %q, want Client (zuletzt gewählt)", reiterNamen[b.u.reiter])
	}
}
