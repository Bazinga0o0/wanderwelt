package modlib

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// Auswahl ist der Wunsch des Nutzers: Gewaehlt sind die Katalog-IDs mit
// Haken (an); die Abhängigkeiten kommen von selbst dazu. Entfernen nennt
// Katalog-IDs, deren eigene Datei gelöscht werden soll (statt sie nur
// auszuschalten).
type Auswahl struct {
	Gewaehlt  []string
	Entfernen []string
}

// Bedingungen sind die Angaben, ob die Bedingung eines Eintrags erfüllt ist.
type Bedingungen struct {
	// NVIDIA: eine NVIDIA-Karte mit Mesh-Shadern wurde erkannt.
	NVIDIA bool
	// Unbekannt: die Erkennung hat nichts ergeben (Fehler): Einträge mit der
	// Bedingung nvidia bleiben wählbar (der Nutzer entscheidet).
	Unbekannt bool
}

// Erfuellt: ob ein Eintrag mit dieser Bedingung gewählt werden darf.
func (b Bedingungen) Erfuellt(bedingung string) bool {
	switch bedingung {
	case "":
		return true
	case api.BedingungNvidia:
		return b.NVIDIA || b.Unbekannt
	}
	return false
}

// Aktion ist ein Schritt des Plans.
type Aktion struct {
	Art  string // Aktion…
	ID   string // Katalog-ID
	Name string
	// Version: die Zielversion (installieren/aktualisieren) bzw. die
	// vorhandene.
	Version string
	// Von: die Datei im Ordner, die geändert wird (aktualisieren: die alte,
	// ausschalten/einschalten/entfernen: die betroffene).
	Von string
	// Datei: die Datei, die entsteht (installieren/aktualisieren) bzw. der
	// neue Name (ausschalten/einschalten).
	Datei string
	// Umbenannt: der Name wurde wegen eines Namenskonflikts mit dem Suffix
	// _wanderwelt versehen.
	Umbenannt bool
	// Groesse: Bytes, die geladen werden (installieren/aktualisieren).
	Groesse int64
	// Grund: warum (etwa „wird von Sodium benötigt“).
	Grund string

	sha512 string
}

// Konflikt ist etwas, das Wanderwelt nicht tut, und warum.
type Konflikt struct {
	ID   string
	Name string
	// Art: "andere_version", "bedingung", "nicht_verfuegbar",
	// "abhaengigkeit", "vom_nutzer_ausgeschaltet".
	Art  string
	Text string
}

// Plan ist, was Anwenden tun würde. Planen hat keine Nebenwirkung.
type Plan struct {
	Ordner string
	// OrdnerAnlegen: der Ordner fehlt und wird (eine Ebene) angelegt.
	OrdnerAnlegen bool
	Aktionen      []Aktion
	Konflikte     []Konflikt
	Warnungen     []string
	// Datenmenge: Summe der Downloads in Bytes.
	Datenmenge int64
	// Signatur ändert sich mit jeder Änderung der Aktionen; Anwenden
	// berechnet den Plan neu und führt ihn nur aus, wenn sie gleich ist.
	Signatur string
}

// Leer: der Plan tut nichts.
func (p *Plan) Leer() bool { return len(p.Aktionen) == 0 }

func katalogIndex(katalog []api.ClientMod) map[string]*api.ClientMod {
	m := make(map[string]*api.ClientMod, len(katalog))
	for i := range katalog {
		m[katalog[i].ID] = &katalog[i]
	}
	return m
}

// abschluss liefert die gewählten IDs samt allen Abhängigkeiten, Abhängigkeiten
// vor den Abhängigen (stabile Reihenfolge nach dem Katalog). von nennt zu jeder
// ID, wer sie wegen einer Abhängigkeit braucht.
func abschluss(katalog []api.ClientMod, idx map[string]*api.ClientMod, gewaehlt map[string]bool) (reihenfolge []string, von map[string]string) {
	von = map[string]string{}
	in := map[string]bool{}
	var besuche func(id, wegen string)
	besuche = func(id, wegen string) {
		if in[id] {
			return
		}
		in[id] = true
		if wegen != "" {
			von[id] = wegen
		}
		m := idx[id]
		if m == nil {
			return
		}
		for _, d := range m.AbhaengigVon {
			besuche(d, idxName(idx, id))
		}
		reihenfolge = append(reihenfolge, id)
	}
	for _, m := range katalog { // Katalogreihenfolge: stabil
		if gewaehlt[m.ID] {
			besuche(m.ID, "")
		}
	}
	return reihenfolge, von
}

func idxName(idx map[string]*api.ClientMod, id string) string {
	if m := idx[id]; m != nil {
		return m.Name
	}
	return id
}

// Planen erstellt den Plan für die Auswahl (ohne etwas zu ändern). Die
// Reihenfolge: zuerst Ausschalten und Entfernen (Abhängige vor ihren
// Abhängigkeiten), dann Einschalten, Mitnutzen, Aktualisieren und
// Installieren (Abhängigkeiten zuerst).
func (v *Verwalter) Planen(ctx context.Context, ordner, ziel string, katalog []api.ClientMod, bed Bedingungen, ausw Auswahl) (*Plan, error) {
	v.lesen.Lock()
	defer v.lesen.Unlock()
	return v.planenGesperrt(ctx, ordner, ziel, katalog, bed, ausw)
}

func (v *Verwalter) planenGesperrt(ctx context.Context, ordner, ziel string, katalog []api.ClientMod, bed Bedingungen, ausw Auswahl) (*Plan, error) {
	p, _, err := v.planenMitZustand(ctx, ordner, ziel, katalog, bed, ausw)
	return p, err
}

// planenMitZustand ist Planen; liefert auch den gelesenen Zustand.
func (v *Verwalter) planenMitZustand(ctx context.Context, ordner, ziel string, katalog []api.ClientMod, bed Bedingungen, ausw Auswahl) (*Plan, *Zustand, error) {
	idx := katalogIndex(katalog)
	for _, id := range slices.Concat(ausw.Gewaehlt, ausw.Entfernen) {
		if idx[id] == nil {
			return nil, nil, fmt.Errorf("%q ist keine Mod des Katalogs", id)
		}
	}
	z, err := v.lesenGesperrt(ctx, ordner, ziel, katalog)
	if err != nil {
		return nil, nil, err
	}
	p := &Plan{Ordner: z.Ordner, OrdnerAnlegen: z.OrdnerFehlt}

	// Nicht installierbar: was nicht verfügbar ist und alles, das darauf
	// aufbaut (Fabric startet ohne die Abhängigkeit nicht). Davon wird nichts
	// geholt, auch nicht die übrigen Abhängigkeiten dieser Mods.
	blockiert := map[string]string{}
	for _, e := range z.Eintraege {
		if e.Status == StatusNichtVerfuegbar {
			blockiert[e.ID] = e.Grund
		}
	}
	for geaendert := true; geaendert; {
		geaendert = false
		for _, m := range katalog {
			if blockiert[m.ID] != "" {
				continue
			}
			for _, d := range m.AbhaengigVon {
				if blockiert[d] != "" {
					blockiert[m.ID] = "Braucht " + idxName(idx, d) + ", und das ist nicht verfügbar."
					geaendert = true
					break
				}
			}
		}
	}

	// Gewünschte Menge: Haken (mit erfüllter Bedingung) und Abhängigkeiten.
	wunsch := map[string]bool{}
	for _, id := range ausw.Gewaehlt {
		m := idx[id]
		switch {
		case !bed.Erfuellt(m.Bedingung):
			p.Konflikte = append(p.Konflikte, Konflikt{ID: id, Name: m.Name, Art: "bedingung",
				Text: "Nicht möglich: Dafür wurde keine passende Grafikkarte erkannt (NVIDIA mit Mesh-Shadern)."})
		case blockiert[id] != "":
			art := "nicht_verfuegbar"
			if z.von(id).Status != StatusNichtVerfuegbar {
				art = "abhaengigkeit"
			}
			p.Konflikte = append(p.Konflikte, Konflikt{ID: id, Name: m.Name, Art: art, Text: blockiert[id]})
		default:
			wunsch[id] = true
		}
	}
	reihenfolge, wegen := abschluss(katalog, idx, wunsch)
	in := map[string]bool{}
	for _, id := range reihenfolge {
		in[id] = true
	}
	entfernen := map[string]bool{}
	for _, id := range ausw.Entfernen {
		if in[id] {
			p.Konflikte = append(p.Konflikte, Konflikt{ID: id, Name: idx[id].Name, Art: "abhaengigkeit",
				Text: "Wird nicht entfernt: Die Mod ist gewählt oder wird von einer gewählten Mod gebraucht."})
			continue
		}
		entfernen[id] = true
	}

	belegt := map[string]bool{} // Dateinamen, die dieser Plan neu vergibt (klein)
	frei := func(name string, eigeneAlte string) bool {
		l := strings.ToLower(name)
		if belegt[l] {
			return false
		}
		if eigeneAlte != "" && gleich(name, eigeneAlte) {
			return true // der Name der eigenen Datei, die ersetzt wird
		}
		return !z.bild.beleg(name) && !z.bild.beleg(name+AusEndung)
	}

	var phase1, phase2 []Aktion
	// Phase 1: Ausschalten und Entfernen, Abhängige zuerst (umgekehrte Reihenfolge).
	for i := len(katalog) - 1; i >= 0; i-- {
		m := katalog[i]
		if in[m.ID] {
			continue
		}
		e := z.von(m.ID)
		switch e.Status {
		case StatusEigen, StatusUpdate:
			if entfernen[m.ID] {
				phase1 = append(phase1, Aktion{Art: AktionEntfernen, ID: m.ID, Name: m.Name, Version: e.Version, Von: e.Datei, sha512: e.eigen.SHA512})
			} else if e.An {
				phase1 = append(phase1, Aktion{Art: AktionAusschalten, ID: m.ID, Name: m.Name, Version: e.Version, Von: e.Datei, Datei: e.eigen.Datei + AusEndung, sha512: e.eigen.SHA512})
			}
		case StatusMitgenutzt:
			if entfernen[m.ID] && e.eigen != nil {
				phase1 = append(phase1, Aktion{Art: AktionVergessen, ID: m.ID, Name: m.Name, Version: e.Version, Von: e.Datei,
					Grund: "Die Datei bleibt, wie sie ist; sie gehört dir."})
			}
		}
	}
	// Phase 2: Einschalten, Mitnutzen, Aktualisieren, Installieren; Abhängigkeiten zuerst.
	for _, id := range reihenfolge {
		m := idx[id]
		e := z.von(id)
		grund := ""
		if w := wegen[id]; w != "" && !wunsch[id] {
			grund = "wird von " + w + " benötigt"
		}
		switch e.Status {
		case StatusNichtVerfuegbar:
			p.Konflikte = append(p.Konflikte, Konflikt{ID: id, Name: m.Name, Art: "nicht_verfuegbar", Text: e.Grund})
		case StatusAndereVersion:
			p.Konflikte = append(p.Konflikte, Konflikt{ID: id, Name: m.Name, Art: "andere_version",
				Text: e.Grund + ". Wanderwelt legt seine Version nicht dazu."})
			if e.Warnung != "" {
				p.Warnungen = append(p.Warnungen, m.Name+": "+e.Warnung)
			}
		case StatusMitgenutzt:
			if !e.An {
				p.Konflikte = append(p.Konflikte, Konflikt{ID: id, Name: m.Name, Art: "vom_nutzer_ausgeschaltet",
					Text: "Bereits vorhanden, aber ausgeschaltet. Wanderwelt schaltet Dateien, die nicht von ihm stammen, nicht ein; schalte sie selbst ein."})
			} else if e.eigen == nil && api.ValidModFileName(e.Datei) {
				phase2 = append(phase2, Aktion{Art: AktionMitnutzen, ID: id, Name: m.Name, Version: e.Version, Von: e.Datei, Grund: "bereits vorhanden – die Datei bleibt unverändert", sha512: m.SHA512})
			}
		case StatusEigen:
			if !e.An {
				phase2 = append(phase2, Aktion{Art: AktionEinschalten, ID: id, Name: m.Name, Version: e.Version, Von: e.Datei, Datei: e.eigen.Datei, Grund: grund, sha512: e.eigen.SHA512})
			}
		case StatusUpdate:
			name, umb, ok := waehleDateiname(m, func(n string) bool { return frei(n, e.eigen.Datei) })
			if !ok {
				p.Konflikte = append(p.Konflikte, Konflikt{ID: id, Name: m.Name, Art: "nicht_verfuegbar", Text: "Kein freier Dateiname für die neue Version."})
				continue
			}
			belegt[strings.ToLower(name)] = true
			phase2 = append(phase2, Aktion{Art: AktionAktualisieren, ID: id, Name: m.Name, Version: m.Version, Von: e.Datei, Datei: name, Umbenannt: umb, Groesse: m.Size, Grund: grund, sha512: m.SHA512})
		case StatusNichtInstalliert:
			name, umb, ok := waehleDateiname(m, func(n string) bool { return frei(n, "") })
			if !ok {
				p.Konflikte = append(p.Konflikte, Konflikt{ID: id, Name: m.Name, Art: "nicht_verfuegbar", Text: "Kein freier Dateiname."})
				continue
			}
			belegt[strings.ToLower(name)] = true
			phase2 = append(phase2, Aktion{Art: AktionInstallieren, ID: id, Name: m.Name, Version: m.Version, Datei: name, Umbenannt: umb, Groesse: m.Size, Grund: grund, sha512: m.SHA512})
		}
	}
	p.Aktionen = append(phase1, phase2...)
	for _, a := range p.Aktionen {
		if a.Art == AktionInstallieren || a.Art == AktionAktualisieren {
			p.Datenmenge += a.Groesse
		}
	}
	p.Signatur = signatur(z.Ordner, p.Aktionen)
	return p, z, nil
}

// waehleDateiname wählt den Namen der neuen Datei: der Name aus der URL, bei
// Belegung mit dem Suffix _wanderwelt (dann _wanderwelt2 … _wanderwelt9).
func waehleDateiname(m *api.ClientMod, frei func(string) bool) (name string, umbenannt, ok bool) {
	basis, err := api.ClientModDatei(*m)
	if err != nil {
		return "", false, false
	}
	if frei(basis) {
		return basis, false, true
	}
	stamm := strings.TrimSuffix(basis, ".jar")
	for i := 1; i <= umbenennVersuche; i++ {
		suffix := UmbenennSuffix
		if i > 1 {
			suffix += fmt.Sprint(i)
		}
		cand := stamm + suffix + ".jar"
		if api.ValidModFileName(cand) && frei(cand) {
			return cand, true, true
		}
	}
	return "", false, false
}

func signatur(ordner string, as []Aktion) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n", filepath.Clean(ordner))
	for _, a := range as {
		fmt.Fprintf(h, "%s|%s|%s|%s|%s|%s\n", a.Art, a.ID, a.Von, a.Datei, a.sha512, a.Version)
	}
	return hex.EncodeToString(h.Sum(nil))
}
