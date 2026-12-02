package fenster

import (
	"cmp"
	"fmt"
	"image"
	"strings"
	"time"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Einstellungen › Client: Launcher und Profil für die Client-Mods wählen
// (Kacheln, Profilliste, Mods-Ordner) und Fabric im Standard-Launcher
// nachinstallieren. Die Erkennung liefert die Instanz (clientdaten.go); die
// gespeicherte Wahl steht im Zustand (Zustand.ClientWahl).

// clientLauncher: die Launcher in der Reihenfolge der Kacheln.
var clientLauncher = [...]struct{ id, name string }{
	{fensterapi.LauncherStandard, "Standard-Minecraft-Launcher"},
	{fensterapi.LauncherModrinth, "Modrinth App"},
	{fensterapi.LauncherLaby, "Laby Client"},
}

// wahlAuftrag ist der Körper der Aktion „clientwahl“.
type wahlAuftrag struct {
	Launcher string `json:"launcher"`
	Profil   string `json:"profil"`
}

// wahlAnsicht gehört zur clientAnsicht.
type wahlAnsicht struct {
	kacheln [len(clientLauncher)]widget.Clickable
	zeilen  map[string]*widget.Clickable
	neu     widget.Clickable
	ordner  widget.Clickable
	fabric  widget.Clickable

	// gemerkt: die eben gewählte (Launcher, Profil), bis der Zustand sie zeigt.
	gemerkt merker[[2]string]
	wartet  bool
	fehler  string

	ordnerFehler string

	fabricWartet bool
	fabricFehler string
	// fabricErfolg: Text nach gelungener Installation (bis „Neu erkennen“).
	fabricErfolg string
}

func (v *wahlAnsicht) zeile(k string) *widget.Clickable {
	if v.zeilen == nil {
		v.zeilen = map[string]*widget.Clickable{}
	}
	c := v.zeilen[k]
	if c == nil {
		c = new(widget.Clickable)
		v.zeilen[k] = c
	}
	return c
}

func launcherAnzeige(id string) string {
	for _, l := range clientLauncher {
		if l.id == id {
			return l.name
		}
	}
	return id
}

// gewaehlt liefert die Wahl, die die Oberfläche zeigt: die gerade
// angeklickte, solange der Zustand sie noch nicht trägt, sonst die des
// Zustands.
func (v *wahlAnsicht) gewaehlt(z *fensterapi.Zustand, jetzt time.Time, runde uint64) (launcher, profil string) {
	p, _ := v.gemerkt.gilt([2]string{z.ClientWahl.Launcher, z.ClientWahl.ProfilID}, jetzt, runde)
	return p[0], p[1]
}

// profilKompatible: Anzahl der kompatiblen Profile.
func profilKompatible(l *fensterapi.ClientLauncher) int {
	n := 0
	for _, p := range l.Profile {
		if p.Kompatibel {
			n++
		}
	}
	return n
}

func erkannterLauncher(e *fensterapi.ClientErkennung, id string) *fensterapi.ClientLauncher {
	if e == nil {
		return nil
	}
	for i := range e.Launcher {
		if e.Launcher[i].Launcher == id {
			return &e.Launcher[i]
		}
	}
	return nil
}

func erkanntesProfil(l *fensterapi.ClientLauncher, id string) *fensterapi.ClientProfil {
	if l == nil {
		return nil
	}
	for i := range l.Profile {
		if l.Profile[i].ID == id {
			return &l.Profile[i]
		}
	}
	return nil
}

// loaderAnzeige: Anzeigename eines Loaders.
func loaderAnzeige(l string) string {
	switch l {
	case "fabric":
		return "Fabric"
	case "vanilla":
		return "Vanilla"
	case "forge":
		return "Forge"
	case "neoforge":
		return "NeoForge"
	case "quilt":
		return "Quilt"
	case "":
		return "Loader unbekannt"
	}
	return strings.ToUpper(l[:1]) + l[1:]
}

// profilMeta: „Minecraft 26.2 · Fabric · geteilt“.
func profilMeta(p fensterapi.ClientProfil) string {
	mc := "Minecraft-Version unbekannt"
	if p.MCVersion != "" {
		mc = "Minecraft " + p.MCVersion
	}
	spiel := "eigenes Spielverzeichnis"
	if p.Geteilt {
		spiel = "geteilt"
	}
	return mc + " · " + loaderAnzeige(p.Loader) + " · " + spiel
}

// kuerzePfad kürzt einen Pfad auf höchstens n Zeichen (Runen): Laufwerk und
// die letzten Ordner bleiben, die Mitte wird „…“ (an einer Ordnergrenze, wenn
// es geht).
func kuerzePfad(p string, n int) string {
	r := []rune(p)
	if len(r) <= n || n < 8 {
		return p
	}
	vorn := 3 // „C:\“
	if len(r) < vorn {
		vorn = len(r)
	}
	for i := len(r) - (n - vorn - 1); i < len(r); i++ {
		if i > vorn && (r[i] == '\\' || r[i] == '/') {
			return string(r[:vorn]) + "…" + string(r[i:])
		}
	}
	rest := n - vorn - 1 // kein Trenner im Rest: mitten im Namen schneiden
	return string(r[:vorn]) + "…" + string(r[len(r)-rest:])
}

// abgleichen wertet Klicks aus (Kacheln, Zeilen, Knöpfe). sel ist die
// gezeigte Wahl.
func (v *wahlAnsicht) abgleichen(gtx layout.Context, u *oberflaeche, s schnappschuss, sel [2]string) {
	e := s.client.e
	for i, l := range clientLauncher {
		if !v.kacheln[i].Clicked(gtx) || v.wartet || sel[0] == l.id {
			continue
		}
		el := erkannterLauncher(e, l.id)
		if el == nil || !el.Gefunden {
			continue
		}
		profil := ""
		if profilKompatible(el) == 1 { // nur eins zur Wahl: gleich nehmen
			for _, p := range el.Profile {
				if p.Kompatibel {
					profil = p.ID
				}
			}
		}
		v.waehlen(gtx, u, s, l.id, profil)
	}
	if el := erkannterLauncher(e, sel[0]); el != nil {
		for _, p := range el.Profile {
			if !v.zeile(sel[0]+"\x00"+p.ID).Clicked(gtx) || v.wartet || !p.Kompatibel || sel[1] == p.ID {
				continue
			}
			v.waehlen(gtx, u, s, sel[0], p.ID)
		}
	}
	if v.neu.Clicked(gtx) && !s.client.laeuft {
		v.fehler, v.ordnerFehler, v.fabricFehler, v.fabricErfolg = "", "", "", ""
		u.d.clientNeuLaden()
	}
	if _, ok := ordnerPfad(s, erkannterLauncher(e, sel[0]), sel); v.ordner.Clicked(gtx) && ok {
		v.ordnerFehler = ""
		u.d.aktion("clientordner", nil, func(err error) {
			if err != nil {
				v.ordnerFehler = err.Error()
			}
		})
	}
	if v.fabric.Clicked(gtx) && !v.fabricWartet {
		v.fabricFragen(u, s)
	}
}

// waehlen schickt die Wahl und zeigt sie gleich; scheitert die Aktion, kehrt
// die Anzeige zurück und der Fehler steht da.
func (v *wahlAnsicht) waehlen(gtx layout.Context, u *oberflaeche, s schnappschuss, launcher, profil string) {
	v.wartet, v.fehler = true, ""
	v.gemerkt.setze([2]string{launcher, profil}, gtx.Now, s.runde)
	u.d.aktion("clientwahl", wahlAuftrag{Launcher: launcher, Profil: profil}, func(err error) {
		v.wartet = false
		if err != nil {
			v.gemerkt = merker[[2]string]{}
			v.fehler = err.Error()
			u.d.clientNeuLaden() // vielleicht ist das Profil inzwischen weg
		}
	})
}

// fabricFragen öffnet die Rückfrage; erst „Installieren“ schickt die Aktion.
func (v *wahlAnsicht) fabricFragen(u *oberflaeche, s schnappschuss) {
	ziel := "26.2"
	if s.client.e != nil && s.client.e.Zielversion != "" {
		ziel = s.client.e.Zielversion
	}
	senden := func() {
		v.fabricWartet, v.fabricFehler, v.fabricErfolg = true, "", ""
		aktionAntwort(u.d, "fabricinstall", nil, func(r fensterapi.FabricErgebnis, err error) {
			v.fabricWartet = false
			if err != nil {
				v.fabricFehler = err.Error()
				return
			}
			text := "Fabric ist eingerichtet (" + r.ID + ")."
			if !r.Neu {
				text = "Fabric war schon eingerichtet (" + r.ID + ")."
			}
			text += " Der Minecraft-Launcher lädt beim ersten Start des Profils die Bibliotheken; war er schon offen, starte ihn einmal neu."
			if r.Hinweis != "" {
				text += " " + r.Hinweis
			}
			v.fabricErfolg = text
			u.zeige("info", "Fabric ist eingerichtet.", time.Now())
			u.d.clientNeuLaden()
		})
	}
	u.frage(rueckfrage{
		titel: "Fabric für Minecraft " + ziel + " installieren?",
		text: "wanderwelt lädt von meta.fabricmc.net die Beschreibung des neuesten stabilen Fabric Loaders und legt genau eine Datei in deinem Minecraft-Ordner ab:\n" +
			`.minecraft\versions\fabric-loader-<Version>-` + ziel + `\fabric-loader-<Version>-` + ziel + ".json\n" +
			"Sonst wird dort nichts geschrieben, und nichts Vorhandenes wird überschrieben.\n\n" +
			"Außerdem zeigt das Launcher-Profil „wanderwelt“ danach auf diese Fabric-Version; deine anderen Profile bleiben, wie sie sind. " +
			"Die Bibliotheken lädt der Minecraft-Launcher selbst beim ersten Start des Profils.",
		ja: "Installieren", nein: "Abbrechen", beiJa: senden,
	})
}

// clientWahlKarten sind die Karten der Wahl (Reihenfolge wie im Reiter).
func (v *wahlAnsicht) karten(u *oberflaeche, s schnappschuss, sel [2]string) []layout.Widget {
	t := u.th
	e := s.client.e
	var teile []layout.Widget

	teile = append(teile, func(gtx layout.Context) layout.Dimensions { return v.kopf(gtx, u, s) })

	// Die gespeicherte Wahl gilt nicht mehr.
	if w := s.z.ClientWahl; (w.Pruefung == fensterapi.ClientPruefungFehlt || w.Pruefung == fensterapi.ClientPruefungInkompatibel) && w.Hinweis != "" {
		teile = append(teile, func(gtx layout.Context) layout.Dimensions {
			return t.meldung(gtx, meldungWarn, "Deine Wahl gilt nicht mehr", w.Hinweis)
		})
	}
	if s.client.err != "" {
		teile = append(teile, func(gtx layout.Context) layout.Dimensions {
			if e == nil {
				return t.meldung(gtx, meldungWarn, "Die Launcher lassen sich gerade nicht lesen", s.client.err)
			}
			return t.meldung(gtx, meldungWarn, "Neu erkennen hat nicht geklappt – die Liste ist vom letzten Mal", s.client.err)
		})
	}
	if v.fehler != "" {
		teile = append(teile, func(gtx layout.Context) layout.Dimensions {
			return t.meldung(gtx, meldungFehler, "Das ging nicht", v.fehler)
		})
	}
	if v.fabricErfolg != "" {
		teile = append(teile, func(gtx layout.Context) layout.Dimensions {
			return t.meldung(gtx, meldungInfo, "Fabric", v.fabricErfolg)
		})
	}

	teile = append(teile, func(gtx layout.Context) layout.Dimensions { return v.kachelReihe(gtx, u, s, sel) })

	if el := erkannterLauncher(e, sel[0]); el != nil {
		teile = append(teile, func(gtx layout.Context) layout.Dimensions { return v.profilKarte(gtx, u, s, el, sel) })
	}

	// Fabric fehlt (nur Standard-Launcher; angeboten, solange kein anderer
	// Launcher gewählt ist).
	if std := erkannterLauncher(e, fensterapi.LauncherStandard); std != nil && std.Gefunden && std.FabricFehlt &&
		(sel[0] == "" || sel[0] == fensterapi.LauncherStandard) {
		ziel := cmp.Or(e.Zielversion, "26.2")
		teile = append(teile, func(gtx layout.Context) layout.Dimensions { return v.fabricKarte(gtx, u, ziel) })
	}
	return teile
}

// kopf: Überschrift, Erklärung, „Neu erkennen“.
func (v *wahlAnsicht) kopf(gtx layout.Context, u *oberflaeche, s schnappschuss) layout.Dimensions {
	t := u.th
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(t.titel("Launcher und Profil für die Mods")),
				layout.Rigid(t.leise("Hier legst du fest, in welchen Minecraft-Launcher und welches Profil wanderwelt später die Client-Mods legt. Die Wahl gilt für diesen PC.")),
			)
		}),
		layout.Rigid(layout.Spacer{Width: 12}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			txt := "Neu erkennen"
			if s.client.laeuft {
				txt = "Liest …"
			}
			return t.knopf(gtx, &v.neu, txt, knopfNeben, !s.client.laeuft)
		}),
	)
}

// kachelReihe: drei gleich breite Kacheln, gleich hoch.
func (v *wahlAnsicht) kachelReihe(gtx layout.Context, u *oberflaeche, s schnappschuss, sel [2]string) layout.Dimensions {
	abstand := gtx.Dp(12)
	n := len(clientLauncher)
	breite := (gtx.Constraints.Max.X - (n-1)*abstand) / n
	g := gtx
	g.Constraints = layout.Constraints{Min: image.Pt(breite, 0), Max: image.Pt(breite, gtx.Constraints.Max.Y)}
	// Erst die Höhen messen (verworfen, mit der Breite des Inhalts), dann mit
	// der größten zeichnen.
	gm := gtx
	gm.Constraints = layout.Constraints{Max: image.Pt(breite-2*gtx.Dp(kachelRand), gtx.Constraints.Max.Y)}
	h := 0
	for _, l := range clientLauncher {
		m := op.Record(gtx.Ops)
		h = max(h, v.kachelInhalt(gm, u, s, l.id, sel).Size.Y)
		m.Stop()
	}
	for i, l := range clientLauncher {
		st := op.Offset(image.Pt(i*(breite+abstand), 0)).Push(gtx.Ops)
		v.kachel(g, u, s, i, l.id, sel, h)
		st.Pop()
	}
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h+2*gtx.Dp(kachelRand))}
}

// kachelRand: Innenabstand der Kachel (dp).
const kachelRand = 14

// kachelInhalt: Name und Status eines Launchers.
func (v *wahlAnsicht) kachelInhalt(gtx layout.Context, u *oberflaeche, s schnappschuss, id string, sel [2]string) layout.Dimensions {
	t := u.th
	el := erkannterLauncher(s.client.e, id)
	gefunden := el != nil && el.Gefunden
	farbe := t.f.text
	if el != nil && !gefunden {
		farbe = t.f.leise
	}
	var status, unten string
	punktFarbe := t.f.aus
	switch {
	case el == nil && s.client.err == "":
		status = "wird gelesen …"
	case el == nil:
		status = "unbekannt"
	case !gefunden:
		status = "nicht gefunden"
	default:
		status = "gefunden"
		punktFarbe = t.f.akzent
		switch k, alle := profilKompatible(el), len(el.Profile); {
		case alle == 0:
			unten = "keine Profile"
		case alle == 1 && k == 1:
			unten = "1 Profil, passt"
		case alle == 1:
			unten = "1 Profil, passt nicht"
		case k == alle:
			unten = fmt.Sprintf("%d Profile, alle passen", alle)
		case k == 0:
			unten = fmt.Sprintf("%d Profile, keins passt", alle)
		default:
			unten = fmt.Sprintf("%d von %d Profilen passen", k, alle)
		}
	}
	if sel[0] == id {
		status += " · gewählt"
	}
	kinder := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.text(gtx, schrift{groesse: 14, fett: true, farbe: farbe}, launcherAnzeige(id))
		}),
		layout.Rigid(layout.Spacer{Height: 6}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return punkt(gtx, punktFarbe, 8) }),
				layout.Rigid(layout.Spacer{Width: 6}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return t.text(gtx, schrift{groesse: 13, farbe: t.f.leise}, status)
				}),
			)
		}),
	}
	if unten != "" {
		kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 2}.Layout), layout.Rigid(t.leise(unten)))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kinder...)
}

// kachel zeichnet eine Launcher-Kachel mit Höhe h (Inhaltshöhe) und Klick.
func (v *wahlAnsicht) kachel(gtx layout.Context, u *oberflaeche, s schnappschuss, i int, id string, sel [2]string, h int) layout.Dimensions {
	t := u.th
	el := erkannterLauncher(s.client.e, id)
	verfuegbar := el != nil && el.Gefunden
	aktiv := verfuegbar && !v.wartet
	gewaehlt := sel[0] == id
	bg, rand := t.f.flaeche, t.f.rand
	switch {
	case gewaehlt:
		bg, rand = t.f.akzentHell, t.f.akzent
	case !verfuegbar:
		bg = t.f.flaeche2
	}
	k := &v.kacheln[i]
	if !verfuegbar { // ausgegraut: kein Klick und kein Tastaturfokus
		return hinterlegt(gtx, bg, rand, 10, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(kachelRand).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = h
				return v.kachelInhalt(gtx, u, s, id, sel)
			})
		})
	}
	if !aktiv { // Auswahl unterwegs: Fokus bleibt, ein Klick tut nichts
		gtx = gtx.Disabled()
	}
	return k.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if aktiv {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		if k.Hovered() && aktiv && !gewaehlt {
			bg = mische(bg, t.f.hover)
		}
		dims := hinterlegt(gtx, bg, rand, 10, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(kachelRand).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = h
				return v.kachelInhalt(gtx, u, s, id, sel)
			})
		})
		if gtx.Focused(k) {
			t.fokusRing(gtx, dims.Size, 10)
		}
		return dims
	})
}

// profilKarte: die Profile des gewählten Launchers, darunter der Mods-Ordner.
func (v *wahlAnsicht) profilKarte(gtx layout.Context, u *oberflaeche, s schnappschuss, el *fensterapi.ClientLauncher, sel [2]string) layout.Dimensions {
	t := u.th
	return t.karteAbstand(gtx, 20, func(gtx layout.Context) layout.Dimensions {
		kinder := []layout.FlexChild{
			layout.Rigid(t.klein("PROFIL · " + strings.ToUpper(launcherAnzeige(el.Launcher)))),
			layout.Rigid(layout.Spacer{Height: 12}.Layout),
		}
		switch {
		case !el.Gefunden:
			kinder = append(kinder, layout.Rigid(t.leise(launcherAnzeige(el.Launcher)+" wurde auf diesem PC nicht gefunden.")))
		case len(el.Profile) == 0:
			kinder = append(kinder, layout.Rigid(t.leise("In diesem Launcher hat wanderwelt keine Profile gefunden.")))
		default:
			kinder = append(kinder, layout.Rigid(t.leise("Wähle das Profil, in dessen Mods-Ordner die Mods später landen. Profile, die nicht zu den Wanderwelt-Mods passen, bleiben ausgegraut.")))
			for _, p := range el.Profile {
				kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 8}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return v.profilZeile(gtx, u, s, el.Launcher, p, sel[1] == p.ID)
				}))
			}
		}
		if h := launcherHinweis(el); h != "" {
			kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 10}.Layout), layout.Rigid(t.leise("Hinweis: "+h)))
		}
		kinder = append(kinder, layout.Rigid(layout.Spacer{Height: 14}.Layout), layout.Rigid(t.trenner), layout.Rigid(layout.Spacer{Height: 14}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.ordnerZeile(gtx, u, s, el, sel) }))
		if v.ordnerFehler != "" {
			kinder = append(kinder, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 8}.Layout(gtx, t.farbig(v.ordnerFehler, t.f.fehler))
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kinder...)
	})
}

// launcherHinweis ist der Hinweis zum Launcher ohne den Satz „Fabric für … fehlt“,
// den die Karte „Fabric fehlt“ ohnehin sagt.
func launcherHinweis(el *fensterapi.ClientLauncher) string {
	var teile []string
	for _, t := range strings.Split(el.Hinweis, "; ") {
		if t = strings.TrimSpace(t); t != "" && !(el.FabricFehlt && strings.HasPrefix(t, "Fabric für ")) {
			teile = append(teile, t)
		}
	}
	return strings.Join(teile, "; ")
}

// radio: Auswahlpunkt einer Profilzeile.
func radio(gtx layout.Context, t *thema, gewaehlt, aktiv bool) layout.Dimensions {
	ring, innen := t.f.leise, t.f.flaeche
	if !aktiv {
		ring, innen = t.f.rand, t.f.flaeche2
	}
	if gewaehlt {
		ring = t.f.akzent
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Stacked(func(gtx layout.Context) layout.Dimensions { return punkt(gtx, ring, 18) }),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions { return punkt(gtx, innen, 14) }),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			if !gewaehlt {
				return layout.Dimensions{}
			}
			return punkt(gtx, t.f.akzent, 8)
		}),
	)
}

// profilZeile: ein Profil der Liste; nur kompatible sind anwählbar.
func (v *wahlAnsicht) profilZeile(gtx layout.Context, u *oberflaeche, s schnappschuss, launcher string, p fensterapi.ClientProfil, gewaehlt bool) layout.Dimensions {
	t := u.th
	k := v.zeile(launcher + "\x00" + p.ID)
	aktiv := p.Kompatibel && !v.wartet
	bg, rand := t.f.flaeche, t.f.rand
	switch {
	case gewaehlt:
		bg, rand = t.f.akzentHell, t.f.akzent
	case !p.Kompatibel:
		bg = t.f.flaeche2
	}
	text, leise := t.f.text, t.f.leise
	if !p.Kompatibel {
		text = t.f.leise
	}
	inhalt := func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return radio(gtx, t, gewaehlt, p.Kompatibel) }),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					kinder := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.text(gtx, schrift{groesse: 14, fett: true, farbe: text}, cmp.Or(p.Name, p.ID))
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.text(gtx, schrift{groesse: 13, farbe: leise}, profilMeta(p))
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							pfad := "Mods-Ordner nicht bestimmbar"
							if p.ModsOrdner != "" {
								pfad = kuerzePfad(p.ModsOrdner, 64)
							}
							return t.text(gtx, schrift{groesse: 12, farbe: leise, mono: true}, pfad)
						}),
					}
					if !p.Kompatibel {
						kinder = append(kinder, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.text(gtx, schrift{groesse: 13, fett: true, farbe: t.f.warnText}, "Nicht wählbar: "+cmp.Or(p.Grund, "passt nicht zu den Wanderwelt-Mods"))
						}))
					}
					if p.Hinweis != "" {
						kinder = append(kinder, layout.Rigid(t.leise("Hinweis: "+p.Hinweis)))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kinder...)
				}),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if p.Kompatibel {
						return t.chip(gtx, "kompatibel", t.f.akzentHell, t.f.akzentText)
					}
					return t.chip(gtx, "nicht wählbar", t.f.aus, t.f.leise)
				}),
			)
		})
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	if !p.Kompatibel { // ausgegraut: kein Klick, kein Tastaturfokus
		return hinterlegt(gtx, bg, rand, 8, inhalt)
	}
	if !aktiv {
		gtx = gtx.Disabled()
	}
	return k.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if aktiv {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		b := bg
		if k.Hovered() && aktiv && !gewaehlt {
			b = mische(bg, t.f.hover)
		}
		dims := hinterlegt(gtx, b, rand, 8, inhalt)
		if gtx.Focused(k) {
			t.fokusRing(gtx, dims.Size, 8)
		}
		return dims
	})
}

// ordnerPfad liefert den Mods-Ordner des gewählten Profils (ok) oder, wenn es
// keinen zu zeigen gibt, den Grund als Text. „Ordner öffnen“ geht nur bei ok:
// Profil gewählt, kompatibel und von der Instanz bestätigt.
func ordnerPfad(s schnappschuss, el *fensterapi.ClientLauncher, sel [2]string) (pfad string, ok bool) {
	p := erkanntesProfil(el, sel[1])
	switch {
	case p == nil && sel[1] == "":
		return "Wähle ein Profil, dann steht hier sein Mods-Ordner.", false
	case p == nil:
		return "Das Profil wird gerade gelesen …", false
	case !p.Kompatibel:
		return "Dieses Profil passt nicht zu den Wanderwelt-Mods.", false
	case p.ModsOrdner == "":
		return "Der Mods-Ordner dieses Profils lässt sich nicht bestimmen.", false
	}
	w := s.z.ClientWahl
	return p.ModsOrdner, w.Pruefung == fensterapi.ClientPruefungOK && w.ProfilID == sel[1] && w.Launcher == sel[0]
}

// ordnerZeile: „Mods-Ordner: <Pfad>“ des gewählten Profils und „Ordner öffnen“.
func (v *wahlAnsicht) ordnerZeile(gtx layout.Context, u *oberflaeche, s schnappschuss, el *fensterapi.ClientLauncher, sel [2]string) layout.Dimensions {
	t := u.th
	pfad, ok := ordnerPfad(s, el, sel)
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(t.klein("MODS-ORDNER")),
				layout.Rigid(layout.Spacer{Height: 4}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !ok {
						return t.text(gtx, schrift{groesse: 13.5, farbe: t.f.leise}, pfad)
					}
					return t.text(gtx, schrift{groesse: 13, farbe: t.f.text, mono: true}, pfad)
				}),
			)
		}),
		layout.Rigid(layout.Spacer{Width: 14}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.knopf(gtx, &v.ordner, "Ordner öffnen", knopfNeben, ok)
		}),
	)
}

// fabricKarte: Fabric fehlt im Standard-Launcher.
func (v *wahlAnsicht) fabricKarte(gtx layout.Context, u *oberflaeche, ziel string) layout.Dimensions {
	t := u.th
	return t.karteAbstand(gtx, 20, func(gtx layout.Context) layout.Dimensions {
		kinder := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return t.text(gtx, schrift{groesse: 15, fett: true, farbe: t.f.text}, "Fabric fehlt für Minecraft "+ziel)
							}),
							layout.Rigid(layout.Spacer{Height: 2}.Layout),
							layout.Rigid(t.leise("Die Wanderwelt-Mods brauchen Fabric. wanderwelt kann es im Standard-Minecraft-Launcher einrichten, ohne den Fabric-Installer und ohne Java. Vorher fragt es dich noch einmal.")),
						)
					}),
					layout.Rigid(layout.Spacer{Width: 16}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						txt := "Fabric installieren"
						if v.fabricWartet {
							txt = "Installiert …"
						}
						return t.knopf(gtx, &v.fabric, txt, knopfHaupt, !v.fabricWartet)
					}),
				)
			}),
		}
		if v.fabricFehler != "" {
			kinder = append(kinder, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 10}.Layout(gtx, t.farbig(v.fabricFehler, t.f.fehler))
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kinder...)
	})
}
