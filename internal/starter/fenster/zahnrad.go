package fenster

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// zahnradZeichen zeichnet ein Zahnrad (acht Zähne, Loch in der Mitte) der
// Kantenlänge n Pixel. loch ist die Farbe des Untergrunds, durch die man das
// Loch sieht. Zähne und Loch haben dieselbe (nicht gerundete) Mitte.
func zahnradZeichen(gtx layout.Context, farbe, loch color.NRGBA, n int) layout.Dimensions {
	f := float32(n)
	mitte := f32.Pt(f/2, f/2)
	aussen, innen, bohrung := f/2, f/2*0.76, f/2*0.30
	const zaehne = 8
	schritt := 2 * math.Pi / zaehne
	pkt := func(r float32, w float64) f32.Point {
		return f32.Pt(mitte.X+r*float32(math.Cos(w)), mitte.Y+r*float32(math.Sin(w)))
	}
	var p clip.Path
	p.Begin(gtx.Ops)
	for i := range zaehne {
		a := float64(i) * schritt
		if i == 0 {
			p.MoveTo(pkt(innen, a-0.30))
		} else {
			p.LineTo(pkt(innen, a-0.30))
		}
		p.LineTo(pkt(aussen, a-0.19))
		p.LineTo(pkt(aussen, a+0.19))
		p.LineTo(pkt(innen, a+0.30))
	}
	p.Close()
	paint.FillShape(gtx.Ops, farbe, clip.Outline{Path: p.End()}.Op())
	// Das Loch als Vieleck um dieselbe Mitte: clip.Ellipse kennt nur ganze
	// Pixel und läge bei ungerader Kantenlänge einen halben Pixel daneben.
	const ecken = 48
	var b clip.Path
	b.Begin(gtx.Ops)
	b.MoveTo(pkt(bohrung, 0))
	for i := 1; i < ecken; i++ {
		b.LineTo(pkt(bohrung, float64(i)*2*math.Pi/ecken))
	}
	b.Close()
	paint.FillShape(gtx.Ops, loch, clip.Outline{Path: b.End()}.Op())
	return layout.Dimensions{Size: image.Pt(n, n)}
}

// zahnradKante: Kantenlänge des Zahnrads in Pixeln für einen Knopf der
// Kantenlänge knopf Pixel. Haben beide dieselbe Parität, setzt layout.Center
// das Zahnrad ohne halben Pixel Versatz genau in die Mitte.
func zahnradKante(gtx layout.Context, d unit.Dp, knopf int) int {
	n := gtx.Dp(d)
	if (knopf-n)%2 != 0 {
		n++
	}
	return n
}

// einstellungenKnopf ist das Zahnrad oben rechts: Es öffnet die Einstellungen
// (zuletzt gewählter Unterreiter). Gewählt ist es, solange ein Reiter der
// Rubrik Einstellungen offen ist.
func (u *oberflaeche) einstellungenKnopf(gtx layout.Context) layout.Dimensions {
	t := u.th
	k := &u.rubrikTabs[rubrikEinstellungen]
	aktiv := false
	if r, ok := rubrikVon(u.reiter); ok && r == rubrikEinstellungen {
		aktiv = true
	}
	return k.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		const kante = 34
		sz := image.Pt(gtx.Dp(kante), gtx.Dp(kante))
		grund, farbe := t.f.flaeche, t.f.leise
		switch {
		case aktiv:
			grund, farbe = t.f.akzentHell, t.f.akzentText
		case k.Hovered():
			grund, farbe = t.f.hover, t.f.text
		}
		gtx.Constraints = layout.Exact(sz)
		rechteck(gtx, sz, grund, sz.X/2)
		if gtx.Focused(k) {
			t.fokusRing(gtx, sz, kante/2)
		}
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return zahnradZeichen(gtx, farbe, grund, zahnradKante(gtx, 18, sz.X))
		})
	})
}
