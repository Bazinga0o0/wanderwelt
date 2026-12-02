package fenster

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Reiter „Mods“: Mod-Bibliothek. Katalog der Client-Mods mit Haken
// und Zustand im Mods-Ordner des gewählten Profils. Die Instanz rechnet
// (Paket modlib, Endpunkte in fensterapi/clientmods.go), das Fenster stellt
// nur dar und fragt:
//
//	Haken setzen → „Änderungen prüfen“ → Plan → Rückfrage (alle Dateien, Download,
//	Konflikte) → bei „Durchführen“ genau dieser Plan → Fortschritt aus dem Zustand.
//
// Nichts geschieht ohne die Rückfrage; einzige Ausnahme ist ein leerer Plan
// (die Instanz sagt „nichts zu tun“): Dann gibt es keine Dateiänderung und nur
// die Haken werden gemerkt. Das Auswerten des Ordners läuft nicht im Takt des
// Zustands (clientmodsdaten.go).

// Reihenfolge und Namen der Kategorien (Konstanten in fensterapi).
var modsKategorien = [...]struct{ id, name string }{
	{fensterapi.ClientModKern, "KERN"},
	{fensterapi.ClientModRender, "DARSTELLUNG"},
	{fensterapi.ClientModShader, "SHADER"},
	{fensterapi.ClientModWanderwelt, "WANDERWELT"},
}

// modsAnfahrt: So lange gilt „Änderung wird gestartet“, wenn der Zustand sie
// nicht zeigt (die Instanz antwortet sonst nie, etwa weil sie neu gestartet ist).
const modsAnfahrt = 30 * time.Second

// modsAnsicht gehört zur clientAnsicht.
type modsAnsicht struct {
	schalter  map[string]*widget.Bool      // Haken je Katalog-ID (der Wunsch, noch nicht angewendet)
	entfernen map[string]*widget.Clickable // „Datei entfernen“ je Katalog-ID
	neu       widget.Clickable
	pruefen   widget.Clickable
	weg       widget.Clickable // Ergebnis ausblenden

	// nr: Auswertung, deren Haken die Schalter tragen.
	nr uint64

	planWartet bool
	// gestartet: „Durchführen“ ist angenommen; der Zustand zeigt die Änderung
	// noch nicht (bis dahin bleibt alles gesperrt).
	gestartet time.Time
	// fehler: Plan oder Durchführen gescheitert. hinweis: Antwort auf einen
	// leeren Plan (hinweisWarn: mit Konflikten oder Warnungen).
	fehler      string
	hinweis     string
	hinweisWarn bool
	// ausgeblendet: Kennung des Ergebnisses, das der Nutzer weggeklickt hat.
	ausgeblendet string
}

func (v *modsAnsicht) schalterFuer(id string) *widget.Bool {
	if v.schalter == nil {
		v.schalter = map[string]*widget.Bool{}
	}
	b := v.schalter[id]
	if b == nil {
		b = new(widget.Bool)
		v.schalter[id] = b
	}
	return b
}

func (v *modsAnsicht) entfernenFuer(id string) *widget.Clickable {
	if v.entfernen == nil {
		v.entfernen = map[string]*widget.Clickable{}
	}
	c := v.entfernen[id]
	if c == nil {
		c = new(widget.Clickable)
		v.entfernen[id] = c
	}
	return c
}

// modsSicht ist, was die Karten zeichnen: die Auswertung (GET) und der
// lebendige Teil des Zustands (Aktion, Fehler, Verfügbarkeit).
type modsSicht struct {
	m    *fensterapi.ClientMods // die Auswertung; nil: noch nicht gelesen
	live fensterapi.ClientMods  // Zustand.ClientMods
	// laedt: eine Auswertung läuft. err: die letzte ist gescheitert.
	laedt bool
	err   string
	// aenderbar: Haken dürfen gesetzt werden (Profil benutzbar, Ordner gelesen,
	// zum jetzigen Profil, nichts läuft).
	aenderbar bool
	// sperre: eine Änderung läuft oder wird gestartet, oder der Plan wird geholt.
	sperre bool
}

func (v *modsAnsicht) sicht(u *oberflaeche, s schnappschuss) modsSicht {
	var live fensterapi.ClientMods
	if s.z != nil {
		live = s.z.ClientMods
	}
	sicht := modsSicht{m: s.mods.m, live: live, laedt: s.mods.laeuft, err: s.mods.err}
	anfahrt := !v.gestartet.IsZero() && live.Aktion.Gestartet.Before(v.gestartet) && u.d.jetzt().Before(v.gestartet.Add(modsAnfahrt))
	sicht.sperre = live.Aktion.Laeuft || anfahrt || v.planWartet
	sicht.aenderbar = s.mods.m != nil && s.mods.m.Gelesen && live.Verfuegbar && !live.Veraltet &&
		!sicht.sperre && !s.mods.laeuft
	return sicht
}

// abgleichen setzt die Haken auf den gespeicherten Wunsch, sobald eine neue
// Auswertung da ist, und wertet die Klicks aus.
func (v *modsAnsicht) abgleichen(gtx layout.Context, u *oberflaeche, s schnappschuss) {
	if m := s.mods.m; m != nil && s.mods.nr != v.nr {
		v.nr = s.mods.nr
		for _, e := range m.Eintraege {
			v.schalterFuer(e.ID).Value = e.Haken
		}
	}
	var live fensterapi.ClientMods
	if s.z != nil {
		live = s.z.ClientMods
	}
	if !v.gestartet.IsZero() && !live.Aktion.Gestartet.Before(v.gestartet) {
		v.gestartet = time.Time{} // der Zustand zeigt die Änderung
	}
	sicht := v.sicht(u, s)
	if m := s.mods.m; m != nil && sicht.aenderbar {
		for _, e := range m.Eintraege {
			if e.Waehlbar && v.schalterFuer(e.ID).Update(gtx) {
				v.kopplung(m, e)
			}
		}
	}

	if v.neu.Clicked(gtx) && !s.mods.laeuft && !sicht.sperre {
		v.fehler, v.hinweis = "", ""
		u.d.modsNeuLaden()
	}
	if v.pruefen.Clicked(gtx) && sicht.aenderbar {
		v.planFragen(u, sicht, nil)
	}
	if m := sicht.m; m != nil {
		for _, e := range m.Eintraege {
			if v.entfernenFuer(e.ID).Clicked(gtx) && sicht.aenderbar && modsEntfernbar(e) {
				v.planFragen(u, sicht, []string{e.ID})
			}
		}
	}
	if v.weg.Clicked(gtx) {
		v.ausgeblendet = modsErgebnisKennung(live)
	}
}

// kopplung: Der Haken von e wurde umgelegt. Ein Eintrag mit Unter-Einträgen
// (Distant Horizons → Fernsicht) nimmt sie mit: Schaltet man ihn an, gehen
// die wählbaren Unter-Einträge mit an (der Nutzer darf sie danach einzeln
// wieder abwählen); schaltet man ihn ab, gehen sie aus, weil sie ohne ihn
// nichts tun.
func (v *modsAnsicht) kopplung(m *fensterapi.ClientMods, e fensterapi.ClientModEintrag) {
	an := v.schalterFuer(e.ID).Value
	for _, k := range modsKinderVon(m.Eintraege, e.ID) {
		if k.Waehlbar {
			v.schalterFuer(k.ID).Value = an
		}
	}
}

// eingerueckt zeichnet w eingerückt, mit senkrechtem Strich links (der Eintrag
// gehört zum darüber).
func (v *modsAnsicht) eingerueckt(gtx layout.Context, u *oberflaeche, w layout.Widget) layout.Dimensions {
	t := u.th
	m := op.Record(gtx.Ops)
	dims := layout.Inset{Left: 18}.Layout(gtx, w)
	call := m.Stop()
	st := op.Offset(image.Pt(gtx.Dp(6), 0)).Push(gtx.Ops)
	rechteck(gtx, image.Pt(gtx.Dp(2), dims.Size.Y), t.f.rand, gtx.Dp(1))
	st.Pop()
	call.Add(gtx.Ops)
	return dims
}

// modsEntfernbar: Der Eintrag hat eine eigene Datei, die sich löschen lässt.
func modsEntfernbar(e fensterapi.ClientModEintrag) bool {
	return e.Datei != "" && (e.Status == fensterapi.ClientModEigen || e.Status == fensterapi.ClientModUpdate)
}

// gewaehlt: die Katalog-IDs mit Haken (in Katalogreihenfolge), ohne ohne.
func (v *modsAnsicht) gewaehlt(m *fensterapi.ClientMods, ohne string) []string {
	var ids []string
	for _, e := range m.Eintraege {
		if e.ID != ohne && e.Waehlbar && v.schalterFuer(e.ID).Value {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

// geaendert: Der Haken eines Eintrags weicht vom gespeicherten Wunsch ab.
func (v *modsAnsicht) geaendert(e fensterapi.ClientModEintrag) bool {
	return e.Waehlbar && v.schalterFuer(e.ID).Value != e.Haken
}

func (v *modsAnsicht) anzahlGeaendert(m *fensterapi.ClientMods) int {
	n := 0
	if m == nil {
		return 0
	}
	for _, e := range m.Eintraege {
		if v.geaendert(e) {
			n++
		}
	}
	return n
}

// planFragen holt den Plan zur gezeigten Auswahl (entfernen: Dateien, die
// gelöscht werden sollen). Gesperrt, bis die Antwort da ist.
func (v *modsAnsicht) planFragen(u *oberflaeche, sicht modsSicht, entfernen []string) {
	if v.planWartet || sicht.m == nil {
		return
	}
	ohne := ""
	if len(entfernen) == 1 {
		ohne = entfernen[0]
	}
	ausw := fensterapi.ClientModsAuswahl{Gewaehlt: v.gewaehlt(sicht.m, ohne), Entfernen: entfernen}
	if ausw.Gewaehlt == nil {
		ausw.Gewaehlt = []string{}
	}
	geaendert := v.anzahlGeaendert(sicht.m) > 0 || len(entfernen) > 0
	v.planWartet, v.fehler, v.hinweis, v.hinweisWarn = true, "", "", false
	u.d.modsPlanen(ausw, func(p *fensterapi.ClientModsPlan, err error) {
		v.planWartet = false
		switch {
		case err != nil:
			v.fehler = err.Error()
		case p == nil || p.PlanID == "":
			v.fehler = "Die Antwort der laufenden wanderwelt ist unvollständig – bitte wanderwelt neu starten."
		default:
			v.planErhalten(u, p, geaendert)
		}
	})
}

// planLeer: Die Instanz sagt „nichts zu tun“ und der Plan enthält wirklich
// nichts, das Dateien ändert.
func planLeer(p *fensterapi.ClientModsPlan) bool {
	return p.Leer && len(p.Aktionen) == 0 && !p.OrdnerAnlegen && p.Datenmenge == 0
}

func hatEntfernen(p *fensterapi.ClientModsPlan) bool {
	for _, a := range p.Aktionen {
		if a.Art == fensterapi.ClientModEntfernen {
			return true
		}
	}
	return false
}

// planErhalten: Ein leerer Plan ist nur ein Hinweis (kein Dialog); sonst
// kommt die Rückfrage, und erst „Durchführen“ schickt genau diesen Plan.
func (v *modsAnsicht) planErhalten(u *oberflaeche, p *fensterapi.ClientModsPlan, geaendert bool) {
	if planLeer(p) {
		v.hinweis = p.Frage
		if v.hinweis == "" {
			v.hinweis = "Im Mods-Ordner gibt es nichts zu ändern."
		}
		v.hinweisWarn = len(p.Konflikte) > 0 || len(p.Warnungen) > 0
		if geaendert {
			// Keine Datei ändert sich; nur der Wunsch (die Haken) wird gemerkt,
			// damit er nach dem Neu-Einlesen nicht zurückspringt.
			v.hinweis += "\nDeine Auswahl ist gemerkt."
			v.anwenden(u, p.PlanID)
		}
		return
	}
	id := p.PlanID // genau dieser Plan
	ja, titel := "Durchführen", "Änderungen an den Mods durchführen?"
	if hatEntfernen(p) {
		ja, titel = "Durchführen und löschen", "Mods ändern und Dateien löschen?"
	}
	u.frage(rueckfrage{
		titel: titel, text: planFrage(p), ja: ja, nein: "Abbrechen", gefahr: hatEntfernen(p),
		beiJa: func() { v.anwenden(u, id) },
	})
}

// anwenden schickt die Plan-ID; die Instanz führt den Plan im Hintergrund aus.
func (v *modsAnsicht) anwenden(u *oberflaeche, planID string) {
	v.gestartet, v.fehler = u.d.jetzt(), ""
	u.d.modsAnwenden(planID, func(_ *fensterapi.ClientModAktion, err error) {
		if err != nil {
			v.gestartet = time.Time{}
			v.fehler = err.Error()
			v.hinweis = ""
		}
	})
}

// planFrage ist der Text der Rückfrage: der der Instanz (mit allen Dateinamen,
// Datenmenge, Konflikten und Warnungen), sonst ein selbst gebauter.
func planFrage(p *fensterapi.ClientModsPlan) string {
	if strings.TrimSpace(p.Frage) != "" {
		return p.Frage
	}
	var b strings.Builder
	fmt.Fprintf(&b, "wanderwelt ändert im Mods-Ordner %s:\n", p.Ordner)
	if p.OrdnerAnlegen {
		b.WriteString("- Der Ordner wird angelegt.\n")
	}
	for _, a := range p.Aktionen {
		t := a.Text
		if t == "" {
			t = strings.TrimSpace(a.Art + " " + a.Name + " " + a.Datei)
		}
		b.WriteString("- " + t + "\n")
	}
	if p.Datenmenge > 0 {
		fmt.Fprintf(&b, "\nDownload: %s.\n", groesse(p.Datenmenge))
	}
	b.WriteString("\nAndere Dateien im Ordner fasst wanderwelt nicht an.")
	for _, k := range p.Konflikte {
		b.WriteString("\n- " + k.Name + ": " + k.Text)
	}
	for _, w := range p.Warnungen {
		b.WriteString("\n- Achtung: " + w)
	}
	return b.String()
}

// modsErgebnisKennung kennzeichnet das beendete Ergebnis (zum Ausblenden).
func modsErgebnisKennung(m fensterapi.ClientMods) string {
	a := m.Aktion
	if !a.Fertig {
		return ""
	}
	return fmt.Sprintf("%d|%s", a.Beendet.UnixNano(), strings.Join(m.Fehler, "\n"))
}

// ---- Karten ----

// karten sind die Karten der Mod-Bibliothek (nach der Wahl von Launcher und Profil).
func (v *modsAnsicht) karten(u *oberflaeche, s schnappschuss) []layout.Widget {
	t := u.th
	sicht := v.sicht(u, s)
	m := sicht.m
	var teile []layout.Widget
	add := func(w layout.Widget) { teile = append(teile, w) }

	add(func(gtx layout.Context) layout.Dimensions { return v.kopf(gtx, u, sicht) })

	// Meldungen
	if sicht.err != "" {
		add(func(gtx layout.Context) layout.Dimensions {
			if m == nil {
				return t.meldung(gtx, meldungWarn, "Die Mod-Bibliothek lässt sich gerade nicht lesen", sicht.err)
			}
			return t.meldung(gtx, meldungWarn, "Neu einlesen hat nicht geklappt – die Liste ist vom letzten Mal", sicht.err)
		})
	}
	if !sicht.live.Verfuegbar {
		txt := sicht.live.Hinweis
		if txt == "" && m != nil {
			txt = m.Hinweis
		}
		if txt == "" {
			txt = "Wähle zuerst unter Einstellungen › Client ein Profil, dann kannst du Mods auswählen."
		}
		add(func(gtx layout.Context) layout.Dimensions {
			return t.meldung(gtx, meldungInfo, "Noch keine Änderungen möglich", txt+" Bis dahin kannst du den Katalog nur ansehen.")
		})
	} else if sicht.live.Veraltet {
		add(func(gtx layout.Context) layout.Dimensions {
			return t.meldung(gtx, meldungInfo, "Das Profil hat gewechselt", "wanderwelt liest den Mods-Ordner neu ein.")
		})
	}
	if m != nil {
		if m.Katalog == "eingebaut" {
			txt := m.KatalogHinweis
			if txt == "" {
				txt = "Es gilt der in wanderwelt eingebaute Katalog."
			}
			add(func(gtx layout.Context) layout.Dimensions {
				return t.meldung(gtx, meldungInfo, "Eingebauter Katalog", txt)
			})
		} else if m.KatalogHinweis != "" {
			add(func(gtx layout.Context) layout.Dimensions {
				return t.meldung(gtx, meldungWarn, "Katalog", m.KatalogHinweis)
			})
		}
		if m.ListeKaputt {
			add(func(gtx layout.Context) layout.Dimensions {
				return t.meldung(gtx, meldungWarn, "Die Verwaltungsliste im Mods-Ordner war unlesbar",
					"wanderwelt hat sie ignoriert und legt beim nächsten Schreiben eine Sicherung an. Deine Dateien bleiben unangetastet; was schon da ist, gilt als nicht von wanderwelt.")
			})
		}
		if m.OrdnerFehlt && sicht.live.Verfuegbar {
			add(func(gtx layout.Context) layout.Dimensions {
				return t.meldung(gtx, meldungInfo, "Der Mods-Ordner gibt es noch nicht", "wanderwelt legt ihn beim ersten Installieren an. Starte das Profil einmal im Minecraft-Launcher, falls der Launcher ihn selbst anlegen soll.")
			})
		}
		if len(m.Hinweise) > 0 {
			txt := strings.Join(m.Hinweise, "\n")
			add(func(gtx layout.Context) layout.Dimensions { return t.meldung(gtx, meldungInfo, "Hinweise", txt) })
		}
	}
	if aus := v.ausstehend(sicht); len(aus) > 0 {
		add(func(gtx layout.Context) layout.Dimensions {
			var zeilen []string
			for _, a := range aus {
				zeilen = append(zeilen, a.Text)
			}
			return t.meldung(gtx, meldungWarn, "Wartet auf den nächsten Start", strings.Join(zeilen, "\n")+
				"\nDie Dateien sind gesperrt, solange Minecraft läuft. wanderwelt holt es nach, sobald es geht.")
		})
	}
	if v.fehler != "" {
		add(func(gtx layout.Context) layout.Dimensions {
			return t.meldung(gtx, meldungFehler, "Das ging nicht", v.fehler)
		})
	}
	if v.hinweis != "" {
		art := meldungInfo
		if v.hinweisWarn {
			art = meldungWarn
		}
		add(func(gtx layout.Context) layout.Dimensions { return t.meldung(gtx, art, "", v.hinweis) })
	}

	// Fortschritt und Ergebnis der Änderung
	if sicht.live.Aktion.Laeuft || (!v.gestartet.IsZero() && sicht.sperre) {
		add(func(gtx layout.Context) layout.Dimensions { return v.laufKarte(gtx, u, sicht.live.Aktion) })
	} else if v.ergebnisSichtbar(sicht.live) {
		add(func(gtx layout.Context) layout.Dimensions { return v.ergebnisKarte(gtx, u, sicht) })
	}

	if m == nil {
		return teile
	}
	add(func(gtx layout.Context) layout.Dimensions { return v.gpuKarte(gtx, u, m.GPU) })

	if len(m.Eintraege) == 0 {
		add(func(gtx layout.Context) layout.Dimensions {
			return t.karteAbstand(gtx, 20, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(t.klein("MODS")),
					layout.Rigid(layout.Spacer{Height: 10}.Layout),
					layout.Rigid(t.leise("Der Katalog ist leer: Es gibt gerade keine Mods zur Auswahl.")),
				)
			})
		})
		return teile
	}
	for _, k := range modsGruppen(m.Eintraege) {
		add(func(gtx layout.Context) layout.Dimensions {
			return v.kategorieKarte(gtx, u, sicht, k)
		})
	}
	add(func(gtx layout.Context) layout.Dimensions { return v.aktionKarte(gtx, u, sicht) })
	return teile
}

// ausstehend: gemerkte Änderungen an gesperrten Dateien (der Zustand ist
// lebendiger als die Auswertung).
func (v *modsAnsicht) ausstehend(sicht modsSicht) []fensterapi.ClientModAusstehend {
	if sicht.live.Gelesen && !sicht.live.Veraltet {
		return sicht.live.Ausstehend
	}
	if sicht.m != nil {
		return sicht.m.Ausstehend
	}
	return nil
}

// ergebnisSichtbar: Es gibt eine beendete Änderung, die nicht weggeklickt ist.
func (v *modsAnsicht) ergebnisSichtbar(m fensterapi.ClientMods) bool {
	k := modsErgebnisKennung(m)
	return k != "" && k != v.ausgeblendet && (len(m.Aktion.Ergebnisse) > 0 || m.Aktion.Fehler != "" || len(m.Fehler) > 0)
}

type modsGruppe struct {
	name      string
	eintraege []fensterapi.ClientModEintrag
	// unter: die Einträge (nach ID), die eingerückt unter dem vorigen stehen.
	unter map[string]bool
}

// modsGruppen ordnet die Einträge nach Kategorie (Reihenfolge der Konstanten,
// unbekannte zuletzt als „WEITERE“); leere Gruppen fehlen.
//
// Einträge aus modsUnter (lodsync) stehen nicht in ihrer eigenen Kategorie,
// sondern eingerückt direkt unter ihrem Elternteil (Distant Horizons), sofern
// es im Katalog steht.
func modsGruppen(es []fensterapi.ClientModEintrag) []modsGruppe {
	ids := map[string]bool{}
	for _, e := range es {
		ids[e.ID] = true
	}
	// oben: die Einträge, die in ihrer Kategorie stehen.
	var oben []fensterapi.ClientModEintrag
	for _, e := range es {
		if p, ok := modsUnter[e.ID]; ok && ids[p] {
			continue
		}
		oben = append(oben, e)
	}
	mitKindern := func(g *modsGruppe, e fensterapi.ClientModEintrag) {
		g.eintraege = append(g.eintraege, e)
		for _, k := range modsKinderVon(es, e.ID) {
			g.eintraege = append(g.eintraege, k)
			if g.unter == nil {
				g.unter = map[string]bool{}
			}
			g.unter[k.ID] = true
		}
	}
	var out []modsGruppe
	bekannt := map[string]bool{}
	for _, k := range modsKategorien {
		bekannt[k.id] = true
		g := modsGruppe{name: k.name}
		for _, e := range oben {
			if e.Kategorie == k.id {
				mitKindern(&g, e)
			}
		}
		if len(g.eintraege) > 0 {
			out = append(out, g)
		}
	}
	rest := modsGruppe{name: "WEITERE"}
	for _, e := range oben {
		if !bekannt[e.Kategorie] {
			mitKindern(&rest, e)
		}
	}
	if len(rest.eintraege) > 0 {
		out = append(out, rest)
	}
	return out
}

// kopf: Überschrift, Erklärung, Profil und Mods-Ordner, „Neu einlesen“.
func (v *modsAnsicht) kopf(gtx layout.Context, u *oberflaeche, sicht modsSicht) layout.Dimensions {
	t := u.th
	m := sicht.m
	kinder := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(t.titel("Mod-Bibliothek")),
						layout.Rigid(t.leise("Freiwillige Mods für dich: Fernsicht und schnellere Darstellung. wanderwelt ändert nichts, ohne vorher zu fragen, und fasst nur Dateien an, die es selbst angelegt hat.")),
					)
				}),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					txt := "Neu einlesen"
					if sicht.laedt {
						txt = "Liest …"
					}
					return t.knopf(gtx, &v.neu, txt, knopfNeben, !sicht.laedt && !sicht.sperre)
				}),
			)
		}),
	}
	if m != nil && sicht.live.Verfuegbar && m.Ordner != "" {
		profil := m.ProfilName
		if profil == "" {
			profil = "gewähltes Profil"
		}
		meta := "Profil „" + profil + "“"
		if m.Launcher != "" {
			meta += " · " + launcherAnzeige(m.Launcher)
		}
		if m.Zielversion != "" {
			meta += " · Minecraft " + m.Zielversion
		}
		kinder = append(kinder,
			layout.Rigid(layout.Spacer{Height: 10}.Layout),
			layout.Rigid(t.klein("MODS-ORDNER")),
			layout.Rigid(layout.Spacer{Height: 2}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.text(gtx, schrift{groesse: 13, farbe: t.f.text, mono: true}, kuerzePfad(m.Ordner, 64))
			}),
			layout.Rigid(t.leise(meta)),
		)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kinder...)
}

// gpuKarte: Ergebnis der Grafikkarten-Erkennung.
func (v *modsAnsicht) gpuKarte(gtx layout.Context, u *oberflaeche, g fensterapi.ClientGPU) layout.Dimensions {
	t := u.th
	return t.karteAbstand(gtx, 20, func(gtx layout.Context) layout.Dimensions {
		label, bg, fg := "keine NVIDIA-Karte erkannt", t.f.aus, t.f.leise
		switch {
		case g.Unbekannt:
			label, bg, fg = "Grafikkarte nicht erkannt", t.f.warnHell, t.f.warnText
		case g.NVIDIA:
			label, bg, fg = "NVIDIA-Karte erkannt", t.f.akzentHell, t.f.akzentText
		}
		kinder := []layout.FlexChild{
			layout.Rigid(t.klein("GRAFIKKARTE")),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.chip(gtx, label, bg, fg) }),
					layout.Rigid(layout.Spacer{Width: 10}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if len(g.Karten) == 0 {
							return layout.Dimensions{}
						}
						return t.text(gtx, schrift{groesse: 13, farbe: t.f.text}, strings.Join(g.Karten, "; "))
					}),
				)
			}),
		}
		if g.Hinweis != "" {
			kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 6}.Layout), layout.Rigid(t.leise(g.Hinweis)))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kinder...)
	})
}

// kategorieKarte: die Einträge einer Kategorie, durch Linien getrennt.
func (v *modsAnsicht) kategorieKarte(gtx layout.Context, u *oberflaeche, sicht modsSicht, g modsGruppe) layout.Dimensions {
	t := u.th
	return t.karteAbstand(gtx, 20, func(gtx layout.Context) layout.Dimensions {
		kinder := []layout.FlexChild{
			layout.Rigid(t.klein(g.name)),
			layout.Rigid(layout.Spacer{Height: 12}.Layout),
		}
		for i, e := range g.eintraege {
			unter := g.unter[e.ID]
			switch {
			case i > 0 && unter:
				kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 10}.Layout))
			case i > 0:
				kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 14}.Layout), layout.Rigid(t.trenner), layout.Rigid(layout.Spacer{Height: 14}.Layout))
			}
			kinder = append(kinder, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !unter {
					return v.eintrag(gtx, u, sicht, e)
				}
				return v.eingerueckt(gtx, u, func(gtx layout.Context) layout.Dimensions { return v.eintrag(gtx, u, sicht, e) })
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kinder...)
	})
}

// modsStatusChip: kurze Marke für den Status eines Eintrags.
func modsStatusChip(t *thema, e fensterapi.ClientModEintrag) (label string, bg, fg color.NRGBA) {
	switch e.Status {
	case fensterapi.ClientModEigen:
		if e.An {
			return "an", t.f.akzentHell, t.f.akzentText
		}
		return "aus", t.f.aus, t.f.leise
	case fensterapi.ClientModUpdate:
		return "Update", t.f.akzentHell, t.f.akzentText
	case fensterapi.ClientModMitgenutzt:
		return "mitgenutzt", t.f.aus, t.f.text
	case fensterapi.ClientModAndereVersion:
		return "andere Version", t.f.warnHell, t.f.warnText
	case fensterapi.ClientModNichtVerfuegbar:
		return "nicht verfügbar", t.f.aus, t.f.leise
	}
	return "nicht installiert", t.f.aus, t.f.leise
}

// modsErklaerung: der Satz, der den Status für den Nutzer einordnet.
func modsErklaerung(e fensterapi.ClientModEintrag) string {
	switch e.Status {
	case fensterapi.ClientModMitgenutzt:
		return "Die Datei gehört dir: wanderwelt nutzt sie mit und fasst sie nicht an."
	case fensterapi.ClientModAndereVersion:
		return "wanderwelt legt keine zweite Version daneben und lässt deine Datei, wie sie ist."
	}
	return ""
}

// needers: für jeden Eintrag die Namen der Mods, die ihn brauchen (aus den
// gerade gesetzten Haken, auch über mehrere Stufen).
func (v *modsAnsicht) gebrauchtVon(m *fensterapi.ClientMods) map[string][]string {
	byID := map[string]fensterapi.ClientModEintrag{}
	for _, e := range m.Eintraege {
		byID[e.ID] = e
	}
	noetig := map[string]bool{}
	var mark func(id string)
	mark = func(id string) {
		if noetig[id] {
			return
		}
		noetig[id] = true
		for _, d := range byID[id].AbhaengigVon {
			mark(d)
		}
	}
	for _, e := range m.Eintraege {
		if e.Waehlbar && v.schalterFuer(e.ID).Value {
			mark(e.ID)
		}
	}
	out := map[string][]string{}
	for _, e := range m.Eintraege {
		if !noetig[e.ID] {
			continue
		}
		for _, d := range e.AbhaengigVon {
			out[d] = append(out[d], e.Name)
		}
	}
	return out
}

// eintrag: ein Katalogeintrag mit Schalter, Status und Hinweisen.
func (v *modsAnsicht) eintrag(gtx layout.Context, u *oberflaeche, sicht modsSicht, e fensterapi.ClientModEintrag) layout.Dimensions {
	t := u.th
	b := v.schalterFuer(e.ID)
	aktiv := sicht.aenderbar && e.Waehlbar
	gelesen := sicht.m != nil && sicht.m.Gelesen
	name, leise := t.f.text, t.f.leise
	if !e.Waehlbar {
		name = t.f.leise
	}

	meta := ""
	if e.Version != "" {
		meta = "Version " + e.Version
	}
	if e.Groesse > 0 {
		if meta != "" {
			meta += " · "
		}
		meta += groesse(e.Groesse)
	}

	text := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.text(gtx, schrift{groesse: 14, fett: true, farbe: name}, e.Name)
		}),
	}
	if meta != "" {
		text = append(text, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.text(gtx, schrift{groesse: 12.5, farbe: leise}, meta)
		}))
	}
	if e.Beschreibung != "" {
		text = append(text, layout.Rigid(layout.Spacer{Height: 4}.Layout), layout.Rigid(t.leise(e.Beschreibung)))
	}
	if gelesen {
		label, bg, fg := modsStatusChip(t, e)
		text = append(text, layout.Rigid(layout.Spacer{Height: 6}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Start}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.chip(gtx, label, bg, fg) }),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if e.StatusText == "" || strings.EqualFold(e.StatusText, label) {
						return layout.Dimensions{}
					}
					return layout.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return t.text(gtx, schrift{groesse: 13, farbe: t.f.text}, e.StatusText)
					})
				}),
			)
		}))
		if x := modsErklaerung(e); x != "" {
			text = append(text, layout.Rigid(layout.Spacer{Height: 2}.Layout), layout.Rigid(t.leise(x)))
		}
	}
	if e.Warnung != "" {
		text = append(text, layout.Rigid(layout.Spacer{Height: 4}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.text(gtx, schrift{groesse: 13, fett: true, farbe: t.f.warnText}, "Achtung: "+e.Warnung)
		}))
	}
	if e.Hinweis != "" { // immer sichtbar (etwa Nvidium und Shader)
		text = append(text, layout.Rigid(layout.Spacer{Height: 4}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.text(gtx, schrift{groesse: 13, farbe: t.f.text}, "Hinweis: "+e.Hinweis)
		}))
	}
	if !e.Waehlbar {
		grund := e.BedingungText
		if grund == "" && e.Status == fensterapi.ClientModNichtVerfuegbar {
			grund = e.StatusText
		}
		if grund == "" {
			grund = "gerade nicht wählbar"
		}
		if !(gelesen && grund == e.StatusText) { // der Statussatz nennt den Grund schon
			text = append(text, layout.Rigid(layout.Spacer{Height: 4}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.text(gtx, schrift{groesse: 13, fett: true, farbe: t.f.warnText}, "Nicht wählbar: "+grund)
			}))
		}
	} else if e.BedingungText != "" {
		text = append(text, layout.Rigid(layout.Spacer{Height: 4}.Layout), layout.Rigid(t.leise(e.BedingungText)))
	}
	if sicht.m != nil && !b.Value {
		if von := v.gebrauchtVon(sicht.m)[e.ID]; len(von) > 0 && e.Waehlbar {
			text = append(text, layout.Rigid(layout.Spacer{Height: 4}.Layout), layout.Rigid(t.leise(
				"Wird von "+liste(von)+" gebraucht und deshalb mit installiert.")))
		}
	}
	if v.geaendert(e) {
		text = append(text, layout.Rigid(layout.Spacer{Height: 6}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.chip(gtx, "Änderung vorgemerkt – noch nicht angewendet", t.f.akzentHell, t.f.akzentText)
		}))
	}
	zeile := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Start}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, text...)
			}),
			layout.Rigid(layout.Spacer{Width: 16}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return t.schalter(gtx, b, aktiv) })
			}),
		)
	})
	kinder := []layout.FlexChild{zeile}
	// „Datei entfernen“ steht unter der Zeile (Tastaturfolge: erst der Haken).
	if gelesen && modsEntfernbar(e) {
		kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 8}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.knopf(gtx, v.entfernenFuer(e.ID), "Datei entfernen", knopfNeben, aktiv)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kinder...)
}

// aktionKarte: „Änderungen prüfen“.
func (v *modsAnsicht) aktionKarte(gtx layout.Context, u *oberflaeche, sicht modsSicht) layout.Dimensions {
	t := u.th
	n := v.anzahlGeaendert(sicht.m)
	txt := "Setze oder entferne Haken und lass dann prüfen, was wanderwelt ändern würde. Erst nach deiner Bestätigung geschieht etwas."
	if n > 0 {
		txt = fmt.Sprintf("Du hast %s geändert. Noch nichts ist angewendet: wanderwelt zeigt dir erst, was es ändern würde, und fragt vorher nach.",
			plural(n, "1 Haken", fmt.Sprintf("%d Haken", n)))
	}
	if sicht.live.Aktion.Laeuft {
		txt = "Eine Änderung läuft gerade; solange sind Haken und Knöpfe gesperrt."
	}
	return t.karteAbstand(gtx, 20, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(t.titel("Änderungen")),
					layout.Rigid(t.leise(txt)),
				)
			}),
			layout.Rigid(layout.Spacer{Width: 16}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := "Änderungen prüfen"
				if v.planWartet {
					l = "Prüft …"
				}
				return t.knopf(gtx, &v.pruefen, l, knopfHaupt, sicht.aenderbar)
			}),
		)
	})
}

// laufKarte: Fortschritt der laufenden Änderung (aus Zustand.ClientMods.Aktion).
func (v *modsAnsicht) laufKarte(gtx layout.Context, u *oberflaeche, a fensterapi.ClientModAktion) layout.Dimensions {
	t := u.th
	return t.karteAbstand(gtx, 20, func(gtx layout.Context) layout.Dimensions {
		kopf := "Änderung läuft"
		if !a.Laeuft {
			kopf = "Änderung wird gestartet …"
		}
		kinder := []layout.FlexChild{
			layout.Rigid(t.klein("FORTSCHRITT")),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.text(gtx, schrift{groesse: 14, fett: true, farbe: t.f.text}, kopf+modsSchritt(a))
			}),
		}
		if a.Text != "" {
			kinder = append(kinder, layout.Rigid(t.leise(a.Text)))
		}
		anteil, hatAnteil := modsAnteil(a)
		if a.Laeuft && hatAnteil {
			kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 10}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.balken(gtx, anteil, t.f.akzent, 8)
			}))
		}
		if s := modsBytes(a); s != "" {
			kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 6}.Layout), layout.Rigid(t.leise(s)))
		}
		kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 8}.Layout), layout.Rigid(t.leise("Bitte lass wanderwelt arbeiten; Haken und Knöpfe sind solange gesperrt.")))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kinder...)
	})
}

// modsSchritt: „ – Schritt 2 von 5“.
func modsSchritt(a fensterapi.ClientModAktion) string {
	if a.Schritte > 0 && a.Schritt > 0 {
		return fmt.Sprintf(" – Schritt %d von %d", min(a.Schritt, a.Schritte), a.Schritte)
	}
	return ""
}

// modsAnteil: Fortschritt 0…1 (Bytes des Schritts, sonst fertige Schritte).
func modsAnteil(a fensterapi.ClientModAktion) (float32, bool) {
	if a.Gesamt > 0 && a.Bytes >= 0 {
		return float32(a.Bytes) / float32(a.Gesamt), true
	}
	if a.Schritte > 0 && a.Schritt > 0 {
		return float32(a.Schritt-1) / float32(a.Schritte), true
	}
	return 0, false
}

// modsBytes: „12 MB von 27 MB geladen“.
func modsBytes(a fensterapi.ClientModAktion) string {
	switch {
	case a.Gesamt > 0:
		return groesse(a.Bytes) + " von " + groesse(a.Gesamt) + " geladen"
	case a.Bytes > 0:
		return groesse(a.Bytes) + " geladen"
	}
	return ""
}

// ergebnisKarte: Ergebnis je Schritt und Fehler der zuletzt beendeten Änderung.
func (v *modsAnsicht) ergebnisKarte(gtx layout.Context, u *oberflaeche, sicht modsSicht) layout.Dimensions {
	t := u.th
	a := sicht.live.Aktion
	return t.karteAbstand(gtx, 20, func(gtx layout.Context) layout.Dimensions {
		kinder := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return t.klein("LETZTE ÄNDERUNG" + modsEnde(a, u.d.jetzt()))(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.knopf(gtx, &v.weg, "Ausblenden", knopfLeise, true)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
		}
		if a.Fehler != "" {
			kinder = append(kinder, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.meldung(gtx, meldungFehler, "Die Änderung ist nicht vollständig gelungen", a.Fehler)
			}), layout.Rigid(layout.Spacer{Height: 8}.Layout))
		}
		for i, r := range a.Ergebnisse {
			if i > 0 {
				kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 6}.Layout))
			}
			kinder = append(kinder, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.ergebnisZeile(gtx, u, r) }))
		}
		if len(a.Ergebnisse) == 0 && a.Fehler == "" {
			kinder = append(kinder, layout.Rigid(t.leise("Es musste keine Datei geändert werden.")))
		}
		if len(sicht.live.Fehler) > 0 {
			kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 8}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.meldung(gtx, meldungWarn, "Gemeldete Fehler", strings.Join(sicht.live.Fehler, "\n"))
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kinder...)
	})
}

// modsEnde: „ · vor 3 Min.“
func modsEnde(a fensterapi.ClientModAktion, jetzt time.Time) string {
	if a.Beendet.IsZero() {
		return ""
	}
	return " · " + gross(seit(a.Beendet, jetzt))
}

// ergebnisZeile: ein Schritt mit Marke (ok, gemerkt, übersprungen, Fehler).
func (v *modsAnsicht) ergebnisZeile(gtx layout.Context, u *oberflaeche, r fensterapi.ClientModErgebnis) layout.Dimensions {
	t := u.th
	label, bg, fg := "ok", t.f.akzentHell, t.f.akzentText
	text := r.Text
	switch {
	case r.Gesperrt:
		label, bg, fg = "gemerkt", t.f.warnHell, t.f.warnText
		if text == "" {
			text = "Die Datei ist gesperrt; die Änderung wird beim nächsten Start angewendet."
		}
	case r.Uebersprungen:
		label, bg, fg = "übersprungen", t.f.aus, t.f.leise
	case !r.Ok:
		label, bg, fg = "Fehler", t.f.fehlerHell, t.f.fehlerText
	}
	if text == "" {
		text = modsArt(r.Art)
		if r.Datei != "" {
			text += ": " + r.Datei
		}
	}
	name := r.Name
	if name == "" {
		name = r.ID
	}
	return layout.Flex{Alignment: layout.Start}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.chip(gtx, label, bg, fg) }),
		layout.Rigid(layout.Spacer{Width: 10}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return t.text(gtx, schrift{groesse: 13, farbe: t.f.text}, name+": "+text)
			})
		}),
	)
}

// modsArt: Art einer Aktion in Nutzersprache.
func modsArt(art string) string {
	switch art {
	case fensterapi.ClientModInstallieren:
		return "installiert"
	case fensterapi.ClientModAktualisieren:
		return "aktualisiert"
	case fensterapi.ClientModAusschalten:
		return "ausgeschaltet"
	case fensterapi.ClientModEinschalten:
		return "eingeschaltet"
	case fensterapi.ClientModEntfernen:
		return "entfernt"
	case fensterapi.ClientModMitnutzen:
		return "wird mitgenutzt"
	case fensterapi.ClientModVergessen:
		return "wird nicht mehr verwaltet"
	}
	return art
}
