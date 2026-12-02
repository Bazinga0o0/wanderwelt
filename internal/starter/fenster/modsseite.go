package fenster

import (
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
	return seite(gtx, &v.liste, v.mods.karten(u, s))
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
