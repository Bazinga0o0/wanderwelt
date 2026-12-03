//go:build windows

package fenster

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
)

// TestZahnradMittig zeichnet das Zahnrad wie im Einstellungsknopf (Knopf
// 34 dp, Zahnrad 18 dp, layout.Center) bei mehreren Skalierungen, auch
// solchen, bei denen Knopf und Zahnrad in Pixeln ungleiche Parität haben
// (1,1 und 1,4), und prüft, dass Zahnrad und Loch genau in der Mitte des
// Knopfs liegen (Schwerpunkt auf weniger als 0,2 Pixel).
func TestZahnradMittig(t *testing.T) {
	weiss := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	schwarz := color.NRGBA{A: 255}
	for _, skala := range []float32{1, 1.1, 1.25, 1.4, 1.5, 1.75, 2} {
		var ops op.Ops
		gtx := testKontext(&ops, image.Pt(200, 200), skala, time.Now())
		sz := image.Pt(gtx.Dp(34), gtx.Dp(34))
		win, err := headless.NewWindow(sz.X, sz.Y)
		if err != nil {
			t.Fatal(err)
		}
		gtx.Constraints = layout.Exact(sz)
		paint.Fill(gtx.Ops, weiss)
		layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return zahnradZeichen(gtx, schwarz, weiss, zahnradKante(gtx, 18, sz.X))
		})
		if err := win.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rectangle{Max: sz})
		if err := win.Screenshot(img); err != nil {
			t.Fatal(err)
		}
		win.Release()

		mx, my := float64(sz.X)/2, float64(sz.Y)/2
		// Zahnrad: Schwerpunkt der Dunkelheit im ganzen Knopf.
		// Loch: Schwerpunkt der Helligkeit nahe der Mitte (innerhalb des
		// Zahnkranzes, Radius 0,6 × halbe Zahnradkante).
		r := 0.6 * float64(gtx.Dp(18)) / 2
		var dx, dy, dm, lx, ly, lm float64
		for y := range sz.Y {
			for x := range sz.X {
				hell := float64(img.RGBAAt(x, y).R) / 255
				px, py := float64(x)+0.5, float64(y)+0.5
				dx += (1 - hell) * px
				dy += (1 - hell) * py
				dm += 1 - hell
				if math.Hypot(px-mx, py-my) <= r {
					lx += hell * px
					ly += hell * py
					lm += hell
				}
			}
		}
		if dm == 0 || lm == 0 {
			t.Fatalf("Skala %v: nichts gezeichnet (Zahnrad %v, Loch %v)", skala, dm, lm)
		}
		pruefe := func(was string, x, y float64) {
			if math.Abs(x-mx) > 0.2 || math.Abs(y-my) > 0.2 {
				t.Errorf("Skala %v (Knopf %d px): %s liegt bei (%.2f, %.2f), Mitte ist (%.2f, %.2f)", skala, sz.X, was, x, y, mx, my)
			}
		}
		pruefe("Zahnrad", dx/dm, dy/dm)
		pruefe("Loch", lx/lm, ly/lm)
	}
}
