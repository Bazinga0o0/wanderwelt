package modlib

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// EintragZustand ist der Zustand eines Katalogeintrags im Ordner.
type EintragZustand struct {
	ID     string
	Status string // Status…
	// An: die Datei (eigene oder mitgenutzte) ist aktiv (nicht .disabled).
	An bool
	// Version: die Version der Datei im Ordner (laut fabric.mod.json, bei
	// eigenen Dateien sonst laut Liste); leer: nichts im Ordner.
	Version string
	// Datei: Dateiname im Ordner (mit .disabled, wenn ausgeschaltet); bei
	// StatusAndereVersion der Name der ersten fremden Datei.
	Datei string
	// Grund: Erklärung zum Status (deutscher Text) für „andere Version“,
	// „nicht verfügbar“ und „mitgenutzt“.
	Grund string
	// Warnung: etwa „Version zu alt für Distant Horizons“.
	Warnung string
	// Weitere: weitere aktive Dateien derselben Mod-ID (zwei Jars derselben
	// Mod starten nicht).
	Weitere []string
	// Ausstehend: eine gemerkte, noch nicht angewendete Änderung (Art).
	Ausstehend string

	eigen *ListenEintrag // gültiger Listeneintrag (Datei und Hash passen)
	datei *Datei         // die Datei dazu
	fremd []*Datei       // aktive fremde Dateien derselben Mod-ID
}

// Zustand ist das Ergebnis von Lesen.
type Zustand struct {
	Ordner string
	// OrdnerFehlt: der Ordner gibt es (noch) nicht; alles gilt als nicht
	// installiert.
	OrdnerFehlt bool
	Eintraege   []EintragZustand // in der Reihenfolge des Katalogs
	// ListeKaputt: .wanderwelt-mods.json war unlesbar (siehe ListenInfo).
	ListeKaputt bool
	Verworfen   int
	// Ausstehend: gemerkte Änderungen an gesperrten Dateien.
	Ausstehend []Ausstehend
	// Hinweise: Auffälligkeiten (viele Dateien, unlesbare Jars …).
	Hinweise []string

	bild  *Ordnerbild
	liste ListenInfo
}

func (z *Zustand) von(id string) *EintragZustand {
	for i := range z.Eintraege {
		if z.Eintraege[i].ID == id {
			return &z.Eintraege[i]
		}
	}
	return nil
}

// Lesen liest den Ordner und wertet jeden Katalogeintrag aus: je Eintrag ein
// Status (siehe Status…). ziel ist die Minecraft-Version der Mods: Einträge
// für eine andere Version und Einträge ohne Hash sind nicht verfügbar. Lesen
// ändert nichts im Ordner. Fehlt der Ordner, ist das Ergebnis „nichts
// installiert“ (OrdnerFehlt); ein Link als Ordner ist ein Fehler.
func (v *Verwalter) Lesen(ctx context.Context, ordner, ziel string, katalog []api.ClientMod) (*Zustand, error) {
	v.lesen.Lock()
	defer v.lesen.Unlock()
	return v.lesenGesperrt(ctx, ordner, ziel, katalog)
}

func (v *Verwalter) lesenGesperrt(ctx context.Context, ordner, ziel string, katalog []api.ClientMod) (*Zustand, error) {
	ordner = filepath.Clean(ordner)
	z := &Zustand{Ordner: ordner}
	if err := PruefeOrdner(ordner); err != nil {
		if !OrdnerFehlt(err) {
			return nil, err
		}
		z.OrdnerFehlt = true
		z.bild = &Ordnerbild{Ordner: ordner, Belegt: map[string]bool{}}
		z.liste = ListenInfo{Liste: Liste{Format: 1}}
	} else {
		var err error
		if z.bild, err = v.leseOrdner(ctx, ordner); err != nil {
			return nil, err
		}
		z.liste = LeseListe(ordner)
	}
	z.ListeKaputt, z.Verworfen = z.liste.Kaputt, z.liste.Verworfen
	z.Ausstehend = append([]Ausstehend(nil), z.liste.Liste.Ausstehend...)
	if z.bild.Viele {
		z.Hinweise = append(z.Hinweise, fmt.Sprintf("Der Ordner hat mehr als %d Einträge; nur die ersten wurden gelesen.", maxDateienImOrdner))
	}

	haengenAn := map[string]bool{} // Katalog-IDs, von denen ein anderer Eintrag abhängt
	for _, m := range katalog {
		for _, d := range m.AbhaengigVon {
			haengenAn[d] = true
		}
	}
	for _, m := range katalog {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e := v.bewerte(z, m, ziel, haengenAn[m.ID])
		for _, a := range z.liste.Liste.ausstehendFuer(m.ID) {
			e.Ausstehend = a.Art
		}
		z.Eintraege = append(z.Eintraege, e)
	}
	return z, nil
}

// bewerte bestimmt den Zustand eines Katalogeintrags (siehe Paketkommentar).
func (v *Verwalter) bewerte(z *Zustand, m api.ClientMod, ziel string, wirdGebraucht bool) EintragZustand {
	e := EintragZustand{ID: m.ID, Status: StatusNichtInstalliert}
	b := z.bild

	// Eigene Datei: Liste und Inhalt müssen zusammenpassen.
	if l := z.liste.Liste.eintrag(m.ID); l != nil && l.ModID == m.ModID {
		if d := b.datei(l.Datei); d != nil {
			if h, err := v.hashVon(d); err == nil && h == l.SHA512 {
				e.eigen, e.datei = l, d
			}
		}
	}
	// Aktive fremde Dateien derselben Mod-ID.
	for _, d := range b.Dateien {
		if d.An && d.Info != nil && d.Info.ModID == m.ModID && d != e.datei {
			e.fremd = append(e.fremd, d)
		}
	}

	switch {
	case e.eigen != nil:
		e.An = e.datei.An
		e.Datei = e.datei.Name
		e.Version = cmpOr(versionVon(e.datei), e.eigen.Version)
		if e.eigen.Modus == ModusMitgenutzt {
			e.Status = StatusMitgenutzt
			e.Grund = "Die Datei war schon da und gehört dir; Wanderwelt ändert sie nie."
			if !e.An {
				e.Grund = "Die Datei war schon da, ist aber ausgeschaltet; Wanderwelt schaltet fremde Dateien nicht ein."
			}
		} else if e.eigen.SHA512 != m.SHA512 && m.SHA512 != "" {
			e.Status = StatusUpdate
		} else {
			e.Status = StatusEigen
		}
	case len(e.fremd) > 0:
		// Gleicher Inhalt wie im Katalog: mitgenutzt, sonst eine andere Version.
		for _, d := range e.fremd {
			if h, err := v.hashVon(d); err == nil && m.SHA512 != "" && h == m.SHA512 {
				e.datei, e.Status, e.An, e.Datei, e.Version = d, StatusMitgenutzt, true, d.Name, versionVon(d)
				e.Grund = "Bereits vorhanden; die Datei gehört dir, Wanderwelt ändert sie nie."
				break
			}
		}
		if e.Status != StatusMitgenutzt {
			d := e.fremd[0]
			e.Status, e.An, e.Datei, e.Version = StatusAndereVersion, true, d.Name, versionVon(d)
			e.Grund = fmt.Sprintf("Andere Version vorhanden (v%s): %s", cmpOr(e.Version, "?"), d.Name)
			if wirdGebraucht && versionAelter(e.Version, m.Version) {
				e.Warnung = fmt.Sprintf("Die vorhandene Version %s ist älter als die geprüfte (%s); Mods, die darauf aufbauen, laufen damit möglicherweise nicht.", e.Version, m.Version)
			}
		}
	}
	for _, d := range e.fremd {
		if d != e.datei && !(e.Status == StatusAndereVersion && d == e.fremd[0]) {
			e.Weitere = append(e.Weitere, d.Name)
		}
	}
	if len(e.Weitere) > 0 {
		e.Warnung = strings.TrimSpace(e.Warnung + " Weitere Datei(en) derselben Mod im Ordner: " + strings.Join(e.Weitere, ", ") + " – zwei Jars derselben Mod starten nicht.")
	}

	if e.Status == StatusNichtInstalliert {
		switch {
		case m.SHA512 == "":
			e.Status, e.Grund = StatusNichtVerfuegbar, "Nicht verfügbar, bis der Koordinator ihn nennt."
		case ziel != "" && m.MCVersion != ziel:
			e.Status, e.Grund = StatusNichtVerfuegbar, "Nicht verfügbar: gebaut für Minecraft "+m.MCVersion+", gewählt ist "+ziel+"."
		}
	}
	return e
}

func versionVon(d *Datei) string {
	if d != nil && d.Info != nil {
		return d.Info.Version
	}
	return ""
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var versionZahlen = regexp.MustCompile(`^[vV]?(\d+(?:\.\d+)*)`)

// versionAelter: a ist (nach den führenden Zahlen) kleiner als b. Lässt sich
// eine Version nicht lesen, ist die Antwort false (kein Alarm ins Blaue).
func versionAelter(a, b string) bool {
	x, y := versionZahlen.FindStringSubmatch(a), versionZahlen.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	xs, ys := strings.Split(x[1], "."), strings.Split(y[1], ".")
	for i := 0; i < len(xs) || i < len(ys); i++ {
		var p, q int
		if i < len(xs) {
			p, _ = strconv.Atoi(xs[i])
		}
		if i < len(ys) {
			q, _ = strconv.Atoi(ys[i])
		}
		if p != q {
			return p < q
		}
	}
	return false
}
