package fenster

import (
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/changelog"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Reiter „Neuigkeiten“ (jedes Mitglied): was sich über die Versionen getan
// hat, neueste oben, je Version nach Neu / Besser / Behoben gruppiert. Die
// Texte stammen aus der eingebetteten CHANGELOG.md (Paket changelog), das
// Fenster braucht dafür weder Netz noch Instanz. Nach einem Update zeigt ein
// Punkt am Reiter, dass es Neues gibt, bis der Reiter einmal geöffnet wurde;
// die zuletzt gesehene Version merkt sich die Instanz je PC (einstellungen.json).

// neuigkeitenAnsicht ist der Zustand des Reiters (nur aus der Fenster-Goroutine).
type neuigkeitenAnsicht struct {
	liste widget.List
	// gesehenLokal: Was dieses Fenster schon als gesehen gemeldet hat; der
	// Punkt verschwindet damit sofort, auch bevor die Instanz antwortet oder
	// wenn sie die Aktion nicht kennt (ältere Instanz).
	gesehenLokal string
}

// laufendeVersion ist die Version, die gerade läuft: die der Instanz, sonst
// die des Fensters. Leer, wenn keine bekannt ist.
func (u *oberflaeche) laufendeVersion(z *fensterapi.Zustand) string {
	if z != nil && z.Version != "" {
		return z.Version
	}
	return u.d.eigeneVersion
}

// neuigkeitenGesehenWert: Was gilt als gesehen, die Meldung der Instanz oder
// die des Fensters, je nachdem, was weiter vorn liegt.
func neuigkeitenGesehenWert(instanz, lokal string) string {
	a, aok := changelog.ParseNummer(instanz)
	b, bok := changelog.ParseNummer(lokal)
	switch {
	case aok && bok && b.Vergleiche(a) > 0, !aok && bok:
		return lokal
	}
	return instanz
}

// neuigkeitenUngesehen sagt, ob es Neuigkeiten gibt, die dieser PC noch nicht
// gesehen hat: Die neueste Version der Liste, die nicht jünger ist als die
// laufende, ist jünger als die zuletzt gesehene (oder es gibt keine). Bei einer
// Entwicklungsversion („dev“, Commit-Kurzform) gibt es keinen Punkt.
func neuigkeitenUngesehen(vs []changelog.Version, laufend, gesehen string) bool {
	jetzt, ok := changelog.ParseNummer(laufend)
	if !ok {
		return false
	}
	for _, v := range vs {
		n, ok := changelog.ParseNummer(v.Nummer)
		if !ok || n.Vergleiche(jetzt) > 0 {
			continue
		}
		g, ok := changelog.ParseNummer(gesehen)
		return !ok || g.Vergleiche(n) < 0
	}
	return false
}

// punktAmReiter: Zeigt der Reiter r einen Punkt? „Neuigkeiten“, solange es
// Ungesehenes gibt, „Mods“, solange Empfohlenes nicht benutzt wird
// (modsUnbenutzt); beides nur, wenn der Reiter nicht offen ist.
func (u *oberflaeche) punktAmReiter(r reiter, z *fensterapi.Zustand) bool {
	if r == reiterMods {
		return u.reiter != reiterMods && modsUnbenutzt(u.modsStand)
	}
	if r != reiterNeuigkeiten || u.reiter == reiterNeuigkeiten {
		return false
	}
	gesehen := ""
	if z != nil {
		gesehen = z.NeuigkeitenGesehen
	}
	return neuigkeitenUngesehen(changelog.Eingebaut(), u.laufendeVersion(z), neuigkeitenGesehenWert(gesehen, u.neu.gesehenLokal))
}

// merkeGesehen meldet der Instanz einmal, dass die laufende Version gesehen
// ist (der Reiter ist offen). Ein Fehler ist harmlos: Lokal gilt es trotzdem
// als gesehen, und beim nächsten Fenster fragt der Reiter wieder.
func (v *neuigkeitenAnsicht) merkeGesehen(u *oberflaeche, z *fensterapi.Zustand) {
	laufend := u.laufendeVersion(z)
	if _, ok := changelog.ParseNummer(laufend); !ok {
		return
	}
	gesehen := ""
	if z != nil {
		gesehen = z.NeuigkeitenGesehen
	}
	if !neuigkeitenUngesehen(changelog.Eingebaut(), laufend, neuigkeitenGesehenWert(gesehen, v.gesehenLokal)) {
		return
	}
	v.gesehenLokal = laufend
	u.d.aktion("neuigkeiten", map[string]string{"version": laufend}, func(error) {})
}

// versionsLage: Wie steht eine Version der Liste zur laufenden?
type versionsLage int

const (
	lageAlt         versionsLage = iota // ältere Version
	lageInstalliert                     // die laufende Version
	lageNeuer                           // neuer als die laufende
)

func versionsLageVon(nummer, laufend string) (versionsLage, bool) {
	l, ok := changelog.ParseNummer(laufend)
	if !ok {
		return lageAlt, false
	}
	n, ok := changelog.ParseNummer(nummer)
	if !ok {
		return lageAlt, false
	}
	switch n.Vergleiche(l) {
	case 0:
		return lageInstalliert, true
	case 1:
		return lageNeuer, true
	}
	return lageAlt, true
}

func (v *neuigkeitenAnsicht) layout(gtx layout.Context, u *oberflaeche, s schnappschuss) layout.Dimensions {
	t := u.th
	v.merkeGesehen(u, s.z)
	laufend := u.laufendeVersion(s.z)
	vs := changelog.Eingebaut()

	teile := []layout.Widget{t.leise("Was sich in wanderwelt getan hat, die neueste Version steht oben.")}
	if len(vs) == 0 {
		teile = append(teile, func(gtx layout.Context) layout.Dimensions {
			return t.meldung(gtx, meldungInfo, "Keine Neuigkeiten", "In diesem wanderwelt sind keine Neuigkeiten hinterlegt.")
		})
	}
	for _, ver := range vs {
		lage, bekannt := versionsLageVon(ver.Nummer, laufend)
		teile = append(teile, func(gtx layout.Context) layout.Dimensions {
			return v.versionKarte(gtx, u, ver, lage, bekannt)
		})
	}
	return seite(gtx, &v.liste, teile)
}

// versionKarte: Kopf mit Nummer, Datum und Marke, darunter die Einträge nach Art.
func (v *neuigkeitenAnsicht) versionKarte(gtx layout.Context, u *oberflaeche, ver changelog.Version, lage versionsLage, bekannt bool) layout.Dimensions {
	t := u.th
	return t.karte(gtx, func(gtx layout.Context) layout.Dimensions {
		kinder := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				marke := func(gtx layout.Context) layout.Dimensions {
					if !bekannt {
						return layout.Dimensions{}
					}
					switch lage {
					case lageInstalliert:
						return t.chip(gtx, "installiert", t.f.akzentHell, t.f.akzentText)
					case lageNeuer:
						return t.chip(gtx, "neu seit deiner Version", t.f.warnHell, t.f.warnText)
					}
					return layout.Dimensions{}
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(t.titel("Version "+ver.Nummer)),
					layout.Rigid(layout.Spacer{Width: 10}.Layout),
					layout.Rigid(t.leise(ver.Datum.Format("02.01.2006"))),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Dimensions{Size: gtx.Constraints.Min}
					}),
					layout.Rigid(marke),
				)
			}),
		}
		for _, art := range changelog.Arten {
			var texte []string
			for _, e := range ver.Eintraege {
				if e.Art == art {
					texte = append(texte, e.Text)
				}
			}
			if len(texte) == 0 {
				continue
			}
			kinder = append(kinder,
				layout.Rigid(layout.Spacer{Height: 12}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.artKopf(gtx, t, art) }),
			)
			for _, txt := range texte {
				kinder = append(kinder,
					layout.Rigid(layout.Spacer{Height: 5}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return eintragZeile(gtx, t, txt) }),
				)
			}
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kinder...)
	})
}

func (v *neuigkeitenAnsicht) artKopf(gtx layout.Context, t *thema, art changelog.Art) layout.Dimensions {
	bg, fg := t.f.flaeche2, t.f.leise
	switch art {
	case changelog.Neu:
		bg, fg = t.f.akzentHell, t.f.akzentText
	case changelog.Behoben:
		bg, fg = t.f.warnHell, t.f.warnText
	}
	return t.chip(gtx, art.String(), bg, fg)
}

// eintragZeile: Aufzählungspunkt und Text, der bei Bedarf umbricht.
func eintragZeile(gtx layout.Context, t *thema, txt string) layout.Dimensions {
	return layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 8, Right: 10, Left: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return punkt(gtx, t.f.leise, 5)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return t.text(gtx, schrift{groesse: 14, farbe: t.f.text}, txt)
		}),
	)
}

// reiterPunkt zeichnet den kleinen Punkt hinter dem Namen des Reiters r, wenn
// er etwas Ungesehenes anzeigt (navigation.go ruft das für jeden Reiter auf).
func (u *oberflaeche) reiterPunkt(gtx layout.Context, r reiter, z *fensterapi.Zustand) layout.Dimensions {
	if !u.punktAmReiter(r, z) {
		return layout.Dimensions{}
	}
	return u.punktZeichnen(gtx)
}

// punktZeichnen: der Punkt selbst (Haupt- und Unterleiste).
func (u *oberflaeche) punktZeichnen(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Left: 5, Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return punkt(gtx, u.th.f.akzent, 7)
	})
}
