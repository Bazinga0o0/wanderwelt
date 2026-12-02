package fenster

import (
	"image"
	"strconv"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Reiter „Mods“: die Mod-Bibliothek (clientmods.go) als eigener Hauptreiter.
// Launcher und Profil, für die sie gilt, wählt man unter Einstellungen › Client.

type modsSeite struct {
	liste widget.List
	mods  modsAnsicht
}

func (v *modsSeite) layout(gtx layout.Context, u *oberflaeche, s schnappschuss) layout.Dimensions {
	v.mods.abgleichen(gtx, u, s)
	teile := v.mods.karten(u, s)
	// Platz unter der letzten Karte, damit die feste Leiste nichts verdeckt.
	teile = append(teile, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Dp(modsLeistenPlatz))}
	})
	gtx.Constraints.Min = gtx.Constraints.Max // die Leiste klebt am unteren Fensterrand
	return layout.Stack{Alignment: layout.SE}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions { return seite(gtx, &v.liste, teile) }),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions { return v.uebernehmen(gtx, u, s) }),
	)
}

// modsLeistenPlatz: Höhe der festen Leiste samt Rand (Platz am Listenende).
const modsLeistenPlatz = 72

// uebernehmen ist die feste Leiste unten rechts im Reiter „Mods“ (bewegt sich
// nicht mit der Liste): „Änderungen übernehmen“, solange die Haken nicht dem
// entsprechen, was im Mods-Ordner ist. Ohne Abweichung gibt es sie nicht. Der
// Knopf fragt wie bisher erst den Plan ab; erst die Rückfrage ändert etwas.
func (v *modsSeite) uebernehmen(gtx layout.Context, u *oberflaeche, s schnappschuss) layout.Dimensions {
	t := u.th
	sicht := v.mods.sicht(u, s)
	n := v.mods.anzahlOffen(sicht.m)
	if n == 0 {
		return layout.Dimensions{}
	}
	txt := plural(n, "1 Änderung", strconv.Itoa(n)+" Änderungen") + " noch nicht übernommen"
	label := "Änderungen übernehmen"
	if v.mods.planWartet {
		label = "Prüft …"
	}
	return layout.Inset{Left: 20, Right: 20, Bottom: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return hinterlegt(gtx, t.f.flaeche, t.f.rand, 14, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 10, Bottom: 10, Left: 16, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						// Der Text bricht um, lässt dem Knopf aber seinen Platz.
						gtx.Constraints.Max.X = max(gtx.Dp(80), min(gtx.Constraints.Max.X-gtx.Dp(230), gtx.Dp(280)))
						return t.text(gtx, schrift{groesse: 13, farbe: t.f.text}, txt)
					}),
					layout.Rigid(layout.Spacer{Width: 14}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.knopf(gtx, &v.mods.pruefen, label, knopfHaupt, sicht.aenderbar)
					}),
				)
			})
		})
	})
}

// modsUnter: Mods, die zu einem anderen gehören. Sie stehen im Reiter
// „Mods“ eingerückt unter ihm und werden mit ihm zusammen an- und
// abgeschaltet (Voreinstellung: an, sobald das Elternteil an ist).
var modsUnter = map[string]string{
	"lodsync": "distanthorizons", // Wanderwelt Fernsicht füllt Distant Horizons
}

// modsKinderVon: die Einträge von es, die unter dem Eintrag eid stehen.
func modsKinderVon(es []fensterapi.ClientModEintrag, eid string) []fensterapi.ClientModEintrag {
	var out []fensterapi.ClientModEintrag
	for _, e := range es {
		if modsUnter[e.ID] == eid {
			out = append(out, e)
		}
	}
	return out
}

// modsInBetrieb: Die Mod ist im Mods-Ordner und wird beim Spielen geladen
// (eigene Datei an, oder eine Datei des Nutzers, die wanderwelt mitnutzt oder
// die in anderer Version vorliegt).
func modsInBetrieb(e fensterapi.ClientModEintrag) bool {
	switch e.Status {
	case fensterapi.ClientModEigen, fensterapi.ClientModUpdate:
		return e.An
	case fensterapi.ClientModMitgenutzt, fensterapi.ClientModAndereVersion:
		return true
	}
	return false
}

// modsUnbenutzt: Es gibt etwas, das der Katalog empfiehlt (Voreinstellung an,
// wählbar), das der Nutzer nicht abgelehnt hat (Haken noch an: der gespeicherte
// Wunsch, solange nichts anderes gewählt ist) und das trotzdem nicht in
// Betrieb ist, etwa Distant Horizons oder die Fernsicht. Das steht als grüner
// Punkt am Reiter „Mods“. Wer eine empfohlene Mod bewusst abwählt und die
// Änderung anwendet, sieht den Punkt dafür nicht mehr. Ohne gelesenen Stand
// (noch nicht ausgewertet) gibt es keinen Punkt.
func modsUnbenutzt(m *fensterapi.ClientMods) bool {
	if m == nil || !m.Gelesen {
		return false
	}
	for _, e := range m.Eintraege {
		if e.Voreinstellung && e.Waehlbar && e.Haken && !modsInBetrieb(e) {
			return true
		}
	}
	return false
}
