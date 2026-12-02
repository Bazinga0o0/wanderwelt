package fenster

import (
	"image"
	"image/color"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Navigation in zwei Ebenen: Die Hauptleiste zeigt Blätter (Start, Welt …)
// und Rubriken (Einstellungen, Admin). Eine Rubrik fasst Blätter zusammen, die
// in einer Unterleiste unter der Hauptleiste stehen. Gewählt ist immer ein
// Blatt (u.reiter); die Rubrik ist nur die Gruppe, in der es steht. Ein Klick
// auf eine Rubrik öffnet den Unterreiter, den der Nutzer dort zuletzt hatte
// (Standard: den ersten).
//
// Neuen Unterreiter anlegen: Konstante in daten.go, Name in reiterNamen,
// Eintrag in rubrikBlaetter, Zweig in oberflaeche.inhalt.

// rubrik ist eine Gruppe von Blättern unter einem Eintrag der Hauptleiste.
type rubrik int

const (
	rubrikEinstellungen rubrik = iota
	rubrikAdmin
	anzahlRubriken
)

var rubrikNamen = [anzahlRubriken]string{"Einstellungen", "Admin"}

// rubrikBlaetter: die Unterreiter je Rubrik, in der Reihenfolge der Leiste.
var rubrikBlaetter = [anzahlRubriken][]reiter{
	rubrikEinstellungen: {reiterHost, reiterBenachrichtigungen, reiterClient},
	rubrikAdmin:         {reiterMitglieder, reiterZustand, reiterServer},
}

var reiterNamen = [anzahlReiter]string{
	reiterStart:              "Start",
	reiterWelt:               "Welt",
	reiterMods:               "Mods",
	reiterEntdecken:          "Entdecken",
	reiterKarte:              "Karte",
	reiterStatistik:          "Statistik",
	reiterLog:                "Log",
	reiterNeuigkeiten:        "Neuigkeiten",
	reiterHost:               "Host",
	reiterBenachrichtigungen: "Benachrichtigungen",
	reiterClient:             "Client",
	reiterMitglieder:         "Mitglieder",
	reiterZustand:            "Zustand",
	reiterServer:             "Server",
}

// hauptEintrag ist ein Eintrag der Hauptleiste: ein Blatt oder eine Rubrik.
type hauptEintrag struct {
	blatt     reiter
	rubrik    rubrik
	istRubrik bool
}

func blattEintrag(r reiter) hauptEintrag { return hauptEintrag{blatt: r} }
func rubrikEintrag(k rubrik) hauptEintrag {
	return hauptEintrag{rubrik: k, istRubrik: true}
}

func (e hauptEintrag) name() string {
	if e.istRubrik {
		return rubrikNamen[e.rubrik]
	}
	return reiterNamen[e.blatt]
}

// hauptleiste: die Einträge der Hauptleiste von links nach rechts (Log und
// Neuigkeiten ganz links, Admin ganz rechts). Die Einstellungen sind kein
// Eintrag der Leiste, sondern das Zahnrad oben rechts im Kopf
// (einstellungenKnopf); ihre Unterreiter stehen wie bei Admin in der
// Unterleiste.
var hauptleiste = []hauptEintrag{
	blattEintrag(reiterLog),
	blattEintrag(reiterNeuigkeiten),
	blattEintrag(reiterStart),
	blattEintrag(reiterWelt),
	blattEintrag(reiterMods),
	blattEintrag(reiterEntdecken),
	blattEintrag(reiterKarte),
	blattEintrag(reiterStatistik),
	rubrikEintrag(rubrikAdmin),
}

// rubrikVon: In welcher Rubrik steht das Blatt r (ok=false: in keiner)?
func rubrikVon(r reiter) (k rubrik, ok bool) {
	for k := range anzahlRubriken {
		for _, b := range rubrikBlaetter[k] {
			if b == r {
				return k, true
			}
		}
	}
	return 0, false
}

// nurAdmin: Reiter, die es nur für Admins gibt.
func nurAdmin(r reiter) bool {
	return r == reiterMitglieder || r == reiterZustand || r == reiterServer
}

// reiterZulaessig: Gibt es das Blatt r für diesen Zustand? (Blätter nur für
// Admins, Reiter Karte nur mit Kartenstand der gewählten Welt.)
func reiterZulaessig(r reiter, admin bool, z *fensterapi.Zustand) bool {
	switch {
	case r < 0 || r >= anzahlReiter:
		return false
	case nurAdmin(r):
		return admin
	case r == reiterKarte:
		_, info := karteInfoFuer(z)
		return info != nil
	}
	return true
}

// unterZulaessig: die Unterreiter der Rubrik k, die es jetzt gibt.
func unterZulaessig(k rubrik, admin bool, z *fensterapi.Zustand) []reiter {
	var rs []reiter
	for _, r := range rubrikBlaetter[k] {
		if reiterZulaessig(r, admin, z) {
			rs = append(rs, r)
		}
	}
	return rs
}

// hauptZulaessig: Gibt es den Eintrag e? Eine Rubrik gibt es, solange sie
// mindestens einen Unterreiter hat (die Admin-Rubrik also nur für Admins).
func hauptZulaessig(e hauptEintrag, admin bool, z *fensterapi.Zustand) bool {
	if e.istRubrik {
		return len(unterZulaessig(e.rubrik, admin, z)) > 0
	}
	return reiterZulaessig(e.blatt, admin, z)
}

// hauptleisteFuer: die Einträge der Hauptleiste, die es jetzt gibt.
func hauptleisteFuer(admin bool, z *fensterapi.Zustand) []hauptEintrag {
	var es []hauptEintrag
	for _, e := range hauptleiste {
		if hauptZulaessig(e, admin, z) {
			es = append(es, e)
		}
	}
	return es
}

// rubrikOeffnen wechselt zur Rubrik k: zum Unterreiter, den der Nutzer dort
// zuletzt hatte, sonst zum ersten, den es gibt.
func (u *oberflaeche) rubrikOeffnen(k rubrik, admin bool, z *fensterapi.Zustand) {
	rs := unterZulaessig(k, admin, z)
	if len(rs) == 0 {
		return
	}
	u.reiter = rs[0]
	if zuletzt := u.zuletzt[k]; zuletzt != reiterStart {
		for _, r := range rs {
			if r == zuletzt {
				u.reiter = r
			}
		}
	}
}

// navigationPflegen setzt u.reiter nach Klicks und Zustand: fällt ein Reiter
// weg (kein Admin mehr, keine Karte), geht es zu Start zurück; Klicks auf
// Haupt- und Unterreiter wechseln; der Unterreiter einer Rubrik wird gemerkt.
func (u *oberflaeche) navigationPflegen(gtx layout.Context, admin bool, z *fensterapi.Zustand) {
	if !reiterZulaessig(u.reiter, admin, z) {
		u.reiter = reiterStart
	}
	for i := range u.tabs {
		if u.tabs[i].Clicked(gtx) && reiterZulaessig(reiter(i), admin, z) {
			u.reiter = reiter(i)
		}
	}
	for k := range u.rubrikTabs {
		if u.rubrikTabs[k].Clicked(gtx) {
			u.rubrikOeffnen(rubrik(k), admin, z)
		}
	}
	if k, ok := rubrikVon(u.reiter); ok {
		u.zuletzt[k] = u.reiter
	}
}

const (
	// leistenAbstand: Innenabstand links und rechts je Reiter; leistenRand: Rand
	// der Leiste links. Der Text des ersten Reiters beginnt so auf dem Inhaltsrand
	// (20 dp). 12 dp Abstand ließen die Hauptleiste eines Admins mit Karte in der
	// Mindestbreite von 720 dp zu knapp (688 von 692 dp).
	leistenAbstand = 10
	leistenRand    = 10
)

// leistenEintrag ist ein Reiter in einer Leiste (Haupt- oder Unterleiste).
type leistenEintrag struct {
	name  string
	klick *widget.Clickable
	aktiv bool
	punkt func(gtx layout.Context) layout.Dimensions // nil: ohne Punkt
}

// reiterLeiste ist die Hauptleiste.
func (u *oberflaeche) reiterLeiste(gtx layout.Context, admin bool, z *fensterapi.Zustand) layout.Dimensions {
	var es []leistenEintrag
	aktiveRubrik, inRubrik := rubrikVon(u.reiter)
	for _, e := range hauptleisteFuer(admin, z) {
		le := leistenEintrag{name: e.name()}
		if e.istRubrik {
			le.klick = &u.rubrikTabs[e.rubrik]
			le.aktiv = inRubrik && aktiveRubrik == e.rubrik
			k := e.rubrik
			le.punkt = func(gtx layout.Context) layout.Dimensions {
				for _, r := range rubrikBlaetter[k] {
					if u.punktAmReiter(r, z) {
						return u.punktZeichnen(gtx)
					}
				}
				return layout.Dimensions{}
			}
		} else {
			r := e.blatt
			le.klick = &u.tabs[r]
			le.aktiv = u.reiter == r
			le.punkt = func(gtx layout.Context) layout.Dimensions { return u.reiterPunkt(gtx, r, z) }
		}
		es = append(es, le)
	}
	return u.hauptLeiste(gtx, es)
}

// unterLeiste ist die Leiste der zweiten Ebene unter der Hauptleiste; ohne
// Rubrik des gewählten Reiters hat sie keine Höhe. Sie hat denselben Fokus
// und dieselbe Bedienung wie die Hauptleiste, sieht aber anders aus: Der
// gewählte Unterreiter ist eine Kapsel, nicht unterstrichen.
func (u *oberflaeche) unterLeiste(gtx layout.Context, admin bool, z *fensterapi.Zustand) layout.Dimensions {
	k, ok := rubrikVon(u.reiter)
	if !ok {
		return layout.Dimensions{}
	}
	t := u.th
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	m := op.Record(gtx.Ops)
	dims := layout.Inset{Top: 7, Bottom: 7, Left: leistenRand, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return u.unterLeisteInhalt(gtx, k, admin, z)
	})
	call := m.Stop()
	rechteck(gtx, dims.Size, t.f.flaeche2, 0)
	call.Add(gtx.Ops)
	st := op.Offset(image.Pt(0, dims.Size.Y-gtx.Dp(1))).Push(gtx.Ops)
	rechteck(gtx, image.Pt(dims.Size.X, gtx.Dp(1)), t.f.rand, 0)
	st.Pop()
	return dims
}

// unterLeisteInhalt: die Kapseln der Rubrik k nebeneinander.
func (u *oberflaeche) unterLeisteInhalt(gtx layout.Context, k rubrik, admin bool, z *fensterapi.Zustand) layout.Dimensions {
	var kinder []layout.FlexChild
	for i, r := range unterZulaessig(k, admin, z) {
		if i > 0 {
			kinder = append(kinder, layout.Rigid(layout.Spacer{Width: 4}.Layout))
		}
		e := leistenEintrag{name: reiterNamen[r], klick: &u.tabs[r], aktiv: u.reiter == r,
			punkt: func(gtx layout.Context) layout.Dimensions { return u.reiterPunkt(gtx, r, z) }}
		kinder = append(kinder, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.unterReiter(gtx, e) }))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, kinder...)
}

// unterReiter zeichnet einen Unterreiter als Kapsel.
func (u *oberflaeche) unterReiter(gtx layout.Context, e leistenEintrag) layout.Dimensions {
	t := u.th
	return e.klick.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		farbe := t.f.leise
		if e.aktiv || e.klick.Hovered() {
			farbe = t.f.text
		}
		if e.aktiv {
			farbe = t.f.akzentText
		}
		inhalt := func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 5, Bottom: 5, Left: leistenAbstand, Right: leistenAbstand}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Start}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.text(gtx, schrift{groesse: 13.5, fett: e.aktiv, farbe: farbe, zeilen: 1}, e.name)
					}),
					layout.Rigid(punktOderNichts(e.punkt)),
				)
			})
		}
		var dims layout.Dimensions
		switch {
		case e.aktiv:
			dims = hinterlegt(gtx, t.f.akzentHell, color.NRGBA{}, 8, inhalt)
		case e.klick.Hovered():
			dims = hinterlegt(gtx, t.f.hover, color.NRGBA{}, 8, inhalt)
		default:
			dims = inhalt(gtx)
		}
		if gtx.Focused(e.klick) {
			t.fokusRing(gtx, dims.Size, 8)
		}
		return dims
	})
}

// hauptLeiste zeichnet die Hauptleiste: Text, bei Wahl dick und mit
// Balken darunter.
func (u *oberflaeche) hauptLeiste(gtx layout.Context, es []leistenEintrag) layout.Dimensions {
	t := u.th
	var kinder []layout.FlexChild
	for _, e := range es {
		kinder = append(kinder, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			k := e.klick
			return k.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				farbe := t.f.leise
				if e.aktiv || k.Hovered() {
					farbe = t.f.text
				}
				dims := layout.Inset{Top: 8, Bottom: 11, Left: leistenAbstand, Right: leistenAbstand}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Start}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.text(gtx, schrift{groesse: 14, fett: e.aktiv, farbe: farbe, zeilen: 1}, e.name)
						}),
						layout.Rigid(punktOderNichts(e.punkt)),
					)
				})
				if e.aktiv {
					h := gtx.Dp(3)
					st := op.Offset(image.Pt(gtx.Dp(leistenAbstand-4), dims.Size.Y-h)).Push(gtx.Ops)
					rechteck(gtx, image.Pt(dims.Size.X-gtx.Dp(2*(leistenAbstand-4)), h), t.f.akzent, h/2)
					st.Pop()
				}
				if gtx.Focused(k) {
					st := op.Offset(image.Pt(gtx.Dp(2), gtx.Dp(3))).Push(gtx.Ops)
					t.fokusRing(gtx, dims.Size.Sub(image.Pt(gtx.Dp(4), gtx.Dp(6))), 6)
					st.Pop()
				}
				return dims
			})
		}))
	}
	return layout.Flex{}.Layout(gtx, kinder...)
}

func punktOderNichts(p func(gtx layout.Context) layout.Dimensions) layout.Widget {
	if p == nil {
		return func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }
	}
	return p
}
