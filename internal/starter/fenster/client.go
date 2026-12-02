package fenster

import (
	"gioui.org/layout"
	"gioui.org/widget"
)

// Reiter „Einstellungen › Client“: Einstellungen für das Mitspielen und den
// Minecraft-Client dieses PCs. Jede Einstellung ist eine Karte (ein Eintrag
// in clientAnsicht.layout, ein Zustandsblock in der Ansicht) und wirkt sofort.
// Der Zustand gehört der Ansicht, nicht dem Reiterwechsel.

type clientAnsicht struct {
	liste widget.List

	// Mit Windows starten (je PC, Standard aus).
	auto        widget.Bool
	autoWartet  bool
	autoFehler  string
	autoGemerkt merker[bool]

	// Minecraft-Launcher beim Klick öffnen (je PC, Standard an).
	launcher        widget.Bool
	launcherWartet  bool
	launcherFehler  string
	launcherGemerkt merker[bool]

	// Launcher und Profil für die Client-Mods (clientwahl.go).
	wahl wahlAnsicht

	// Mod-Bibliothek unter der Wahl (clientmods.go).
	mods modsAnsicht
}

func (v *clientAnsicht) layout(gtx layout.Context, u *oberflaeche, s schnappschuss) layout.Dimensions {
	v.autoAbgleichen(gtx, u, s)
	v.launcherAbgleichen(gtx, u, s)
	l, p := v.wahl.gewaehlt(s.z, gtx.Now, s.runde)
	sel := [2]string{l, p}
	v.wahl.abgleichen(gtx, u, s, sel)
	v.mods.abgleichen(gtx, u, s)
	// Die Klicks können die Wahl schon geändert haben.
	l, p = v.wahl.gewaehlt(s.z, gtx.Now, s.runde)
	teile := v.wahl.karten(u, s, [2]string{l, p})
	teile = append(teile, v.mods.karten(u, s)...)
	teile = append(teile,
		func(gtx layout.Context) layout.Dimensions { return v.launcherKarte(gtx, u) },
		func(gtx layout.Context) layout.Dimensions { return v.windowsKarte(gtx, u) },
	)
	return seite(gtx, &v.liste, teile)
}

// launcherAbgleichen bringt den Schalter auf den Stand des Zustands und
// schickt eine Umlegung an die Instanz.
func (v *clientAnsicht) launcherAbgleichen(gtx layout.Context, u *oberflaeche, s schnappschuss) {
	if !v.launcherWartet {
		v.launcher.Value, _ = v.launcherGemerkt.gilt(!s.z.LauncherAus, gtx.Now, s.runde)
	}
	if v.launcher.Update(gtx) && !v.launcherWartet {
		an, jetzt, runde := v.launcher.Value, gtx.Now, s.runde
		v.launcherWartet, v.launcherFehler = true, ""
		u.d.aktion("launcher", map[string]bool{"an": an}, func(err error) {
			v.launcherWartet = false
			if err != nil {
				v.launcherFehler = err.Error()
				return
			}
			v.launcherGemerkt.setze(an, jetzt, runde)
		})
	}
}

func (v *clientAnsicht) launcherKarte(gtx layout.Context, u *oberflaeche) layout.Dimensions {
	t := u.th
	return t.karteAbstand(gtx, 20, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(t.klein("MINECRAFT")),
			layout.Rigid(layout.Spacer{Height: 14}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return schalterZeile(gtx, t, "Minecraft-Launcher beim Klick öffnen",
					"Beim Hosten und Mitspielen öffnet wanderwelt den Minecraft-Launcher. Ist das aus, öffnest du ihn selbst und wählst das Profil wanderwelt; das Profil legt wanderwelt trotzdem an. Gilt für diesen PC.",
					&v.launcher, !v.launcherWartet)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if v.launcherFehler == "" {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: 8}.Layout(gtx, t.farbig(v.launcherFehler, t.f.fehler))
			}),
		)
	})
}

// autoAbgleichen bringt den Schalter „Mit Windows starten“ auf den Stand des
// Zustands und schickt eine Umlegung an die Instanz.
func (v *clientAnsicht) autoAbgleichen(gtx layout.Context, u *oberflaeche, s schnappschuss) {
	if !v.autoWartet {
		v.auto.Value, _ = v.autoGemerkt.gilt(s.z.Autostart, gtx.Now, s.runde)
	}
	if v.auto.Update(gtx) && !v.autoWartet {
		an, jetzt, runde := v.auto.Value, gtx.Now, s.runde
		v.autoWartet, v.autoFehler = true, ""
		u.d.aktion("autostart", map[string]bool{"an": an}, func(err error) {
			v.autoWartet = false
			if err != nil {
				v.autoFehler = err.Error()
				return
			}
			v.autoGemerkt.setze(an, jetzt, runde)
		})
	}
}

func (v *clientAnsicht) windowsKarte(gtx layout.Context, u *oberflaeche) layout.Dimensions {
	t := u.th
	return t.karteAbstand(gtx, 20, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(t.klein("WINDOWS")),
			layout.Rigid(layout.Spacer{Height: 14}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return schalterZeile(gtx, t, "Mit Windows starten", "wanderwelt startet nach der Anmeldung im Infobereich der Taskleiste.", &v.auto, !v.autoWartet)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if v.autoFehler == "" {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: 8}.Layout(gtx, t.farbig(v.autoFehler, t.f.fehler))
			}),
		)
	})
}
