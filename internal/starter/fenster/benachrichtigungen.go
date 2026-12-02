package fenster

import (
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Reiter „Einstellungen › Benachrichtigungen“: ein Schalter je Windows-Hinweis.
// Jeder Schalter wirkt sofort (Aktion „benachrichtigung“). Der Zustand der
// Schalter gehört dieser Ansicht, nicht dem Reiterwechsel.

type benachAnsicht struct {
	liste widget.List

	// Ein Schalter je Windows-Hinweis (Schlüssel: Art).
	benach        map[string]*widget.Bool
	benachWartet  map[string]bool
	benachGemerkt map[string]*merker[bool]
	benachFehler  string
}

func (v *benachAnsicht) layout(gtx layout.Context, u *oberflaeche, s schnappschuss) layout.Dimensions {
	z := s.z
	v.benachAbgleichen(gtx, u, z, s.runde)
	return seite(gtx, &v.liste, []layout.Widget{
		func(gtx layout.Context) layout.Dimensions { return v.benachKarte(gtx, u, z) },
	})
}

// benachAbgleichen bringt die Schalter der Windows-Hinweise auf den Stand des
// Zustands und schickt Umlegungen an die Instanz.
func (v *benachAnsicht) benachAbgleichen(gtx layout.Context, u *oberflaeche, z *fensterapi.Zustand, runde uint64) {
	if v.benach == nil {
		v.benach, v.benachWartet, v.benachGemerkt = map[string]*widget.Bool{}, map[string]bool{}, map[string]*merker[bool]{}
	}
	for _, sw := range z.Benachrichtigungen {
		art := sw.Art
		b := v.benach[art]
		if b == nil {
			b, v.benachGemerkt[art] = new(widget.Bool), new(merker[bool])
			v.benach[art] = b
		}
		if !v.benachWartet[art] {
			b.Value, _ = v.benachGemerkt[art].gilt(sw.An, gtx.Now, runde)
		}
		if b.Update(gtx) && !v.benachWartet[art] {
			an, jetzt := b.Value, gtx.Now
			v.benachWartet[art], v.benachFehler = true, ""
			u.d.aktion("benachrichtigung", map[string]any{"art": art, "an": an}, func(err error) {
				v.benachWartet[art] = false
				if err != nil {
					v.benachFehler = err.Error()
					return
				}
				v.benachGemerkt[art].setze(an, jetzt, runde)
			})
		}
	}
}

func (v *benachAnsicht) benachKarte(gtx layout.Context, u *oberflaeche, z *fensterapi.Zustand) layout.Dimensions {
	t := u.th
	if len(z.Benachrichtigungen) == 0 {
		// ältere Instanz: kennt die Hinweise noch nicht
		return t.karte(gtx, func(gtx layout.Context) layout.Dimensions {
			return t.meldung(gtx, meldungInfo, "Noch keine Hinweise", "Die laufende wanderwelt-Version kennt die Windows-Hinweise noch nicht – bitte wanderwelt neu starten.")
		})
	}
	discord := "Discord-Kanal der Gruppe: aus"
	if z.Status != nil && z.Status.DiscordChannel {
		discord = "Discord-Kanal der Gruppe: an"
	}
	zeilen := []layout.FlexChild{
		layout.Rigid(t.klein("BENACHRICHTIGUNGEN")),
		layout.Rigid(layout.Spacer{Height: 10}.Layout),
		layout.Rigid(t.leise("Windows-Hinweise zu dem, was in der Gruppe passiert – auch bei geschlossenem Fenster. " +
			"Was du selbst auslöst, zeigt wanderwelt nicht doppelt.")),
	}
	for _, sw := range z.Benachrichtigungen {
		b := v.benach[sw.Art]
		if b == nil {
			continue
		}
		zeilen = append(zeilen,
			layout.Rigid(layout.Spacer{Height: 14}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return schalterZeile(gtx, t, sw.Titel, sw.Hilfe, b, !v.benachWartet[sw.Art])
			}))
	}
	zeilen = append(zeilen,
		layout.Rigid(layout.Spacer{Height: 16}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.trenner(gtx) }),
		layout.Rigid(layout.Spacer{Height: 12}.Layout),
		layout.Rigid(t.leise(discord+". Ein Admin kann Meldungen der Gruppe in einen Discord-Kanal schicken lassen.")),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if v.benachFehler == "" {
				return layout.Dimensions{}
			}
			return layout.Inset{Top: 8}.Layout(gtx, t.farbig(v.benachFehler, t.f.fehler))
		}),
	)
	return t.karteAbstand(gtx, 20, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, zeilen...)
	})
}
