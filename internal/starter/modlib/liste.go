package modlib

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// ListenEintrag ist eine Mod der Verwaltungsliste. Datei ist der Dateiname
// ohne ".disabled" (ob die Mod an ist, zeigt die Endung der Datei im Ordner).
type ListenEintrag struct {
	ID      string    `json:"id"`      // Katalog-ID
	ModID   string    `json:"mod_id"`  // Fabric-Mod-ID
	Version string    `json:"version"` // Version laut Katalog bzw. fabric.mod.json
	SHA512  string    `json:"sha512"`
	Datei   string    `json:"datei"`
	Modus   string    `json:"modus"` // ModusEigen | ModusMitgenutzt
	Zeit    time.Time `json:"zeit"`
}

// Ausstehend ist eine Änderung, die an einer gesperrten Datei scheiterte und
// beim nächsten Mal angewendet wird (nur Ausschalten, Einschalten und
// Entfernen: lokal, schon bestätigt, ohne Download).
type Ausstehend struct {
	Art   string    `json:"art"` // AktionAusschalten | AktionEinschalten | AktionEntfernen
	ID    string    `json:"id"`
	Datei string    `json:"datei"`
	Zeit  time.Time `json:"zeit"`
}

// Liste ist der Inhalt von .wanderwelt-mods.json.
type Liste struct {
	Format     int             `json:"format"`
	Mods       []ListenEintrag `json:"mods"`
	Ausstehend []Ausstehend    `json:"ausstehend,omitempty"`
}

// eintrag liefert den Listeneintrag zur Katalog-ID.
func (l Liste) eintrag(id string) *ListenEintrag {
	for i := range l.Mods {
		if l.Mods[i].ID == id {
			return &l.Mods[i]
		}
	}
	return nil
}

func (l *Liste) setze(e ListenEintrag) {
	for i := range l.Mods {
		if l.Mods[i].ID == e.ID {
			l.Mods[i] = e
			return
		}
	}
	l.Mods = append(l.Mods, e)
}

func (l *Liste) entferne(id string) {
	out := l.Mods[:0]
	for _, e := range l.Mods {
		if e.ID != id {
			out = append(out, e)
		}
	}
	l.Mods = out
}

func (l Liste) ausstehendFuer(id string) []Ausstehend {
	var out []Ausstehend
	for _, a := range l.Ausstehend {
		if a.ID == id {
			out = append(out, a)
		}
	}
	return out
}

func (l *Liste) vergissAusstehend(id string) {
	out := l.Ausstehend[:0]
	for _, a := range l.Ausstehend {
		if a.ID != id {
			out = append(out, a)
		}
	}
	l.Ausstehend = out
}

func (l *Liste) merkeAusstehend(a Ausstehend) {
	l.vergissAusstehend(a.ID)
	if len(l.Ausstehend) < maxAusstehend {
		l.Ausstehend = append(l.Ausstehend, a)
	}
}

// ListenInfo ist das Ergebnis des Lesens der Liste.
type ListenInfo struct {
	Liste Liste
	// Kaputt: die Datei war unlesbar (kein JSON, zu groß, kein normaler
	// Dateityp). Die Liste ist dann leer; vor dem Schreiben wird die kaputte
	// Datei als .wanderwelt-mods.json.kaputt aufgehoben. Bisher
	// installierte Dateien gelten damit nicht mehr als eigen (Hash gleich:
	// mitgenutzt, sonst „andere Version“) und bleiben unberührt.
	Kaputt bool
	// Verworfen: Zahl der Einträge, die die Prüfung nicht bestanden haben
	// (ungültiger Dateiname, Hash, Modus …) und ignoriert wurden.
	Verworfen int
	// Vorhanden: die Datei gibt es.
	Vorhanden bool
}

// LeseListe liest die Verwaltungsliste im Ordner. Jeder Eintrag wird
// geprüft; ein manipulierter Eintrag (etwa ein Dateiname mit Pfadteilen) wird
// verworfen, nie benutzt.
func LeseListe(ordner string) ListenInfo {
	pfad := filepath.Join(ordner, ListeName)
	fi, err := os.Lstat(pfad)
	if errors.Is(err, fs.ErrNotExist) {
		return ListenInfo{Liste: Liste{Format: 1}}
	}
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxListeBytes {
		return ListenInfo{Liste: Liste{Format: 1}, Kaputt: true, Vorhanden: true}
	}
	f, err := os.Open(pfad)
	if err != nil {
		return ListenInfo{Liste: Liste{Format: 1}, Kaputt: true, Vorhanden: true}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxListeBytes+1))
	if err != nil || len(data) > maxListeBytes {
		return ListenInfo{Liste: Liste{Format: 1}, Kaputt: true, Vorhanden: true}
	}
	var roh Liste
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &roh); err != nil {
		return ListenInfo{Liste: Liste{Format: 1}, Kaputt: true, Vorhanden: true}
	}
	info := ListenInfo{Liste: Liste{Format: 1}, Vorhanden: true}
	gesehen := map[string]bool{}
	for _, e := range roh.Mods {
		if len(info.Liste.Mods) >= maxListeEintraege || !gueltigerListenEintrag(e) || gesehen[e.ID] {
			info.Verworfen++
			continue
		}
		gesehen[e.ID] = true
		info.Liste.Mods = append(info.Liste.Mods, e)
	}
	for _, a := range roh.Ausstehend {
		switch a.Art {
		case AktionAusschalten, AktionEinschalten, AktionEntfernen:
		default:
			info.Verworfen++
			continue
		}
		if !api.ValidClientModID(a.ID) || !api.ValidModFileName(a.Datei) || len(info.Liste.Ausstehend) >= maxAusstehend {
			info.Verworfen++
			continue
		}
		info.Liste.Ausstehend = append(info.Liste.Ausstehend, a)
	}
	return info
}

func gueltigerListenEintrag(e ListenEintrag) bool {
	return api.ValidClientModID(e.ID) && gueltigeModID(e.ModID) && api.ValidModFileName(e.Datei) &&
		(e.Modus == ModusEigen || e.Modus == ModusMitgenutzt) && len(e.SHA512) == 128 && istHexKlein(e.SHA512) &&
		len(e.Version) <= 80
}

func istHexKlein(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// SchreibeListe schreibt die Liste atomar (Temp-Datei im Ordner, Sync,
// Umbenennen). War die bisherige Datei kaputt, wird sie vorher als
// .wanderwelt-mods.json.kaputt aufgehoben.
func (v *Verwalter) schreibeListe(ordner string, info *ListenInfo) error {
	pfad := filepath.Join(ordner, ListeName)
	if fi, err := os.Lstat(pfad); err == nil {
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("%s ist keine normale Datei; Wanderwelt schreibt sie nicht", ListeName)
		}
		if info.Kaputt {
			if err := v.rename(pfad, pfad+".kaputt"); err != nil {
				return fmt.Errorf("die kaputte %s lässt sich nicht beiseitelegen: %w", ListeName, err)
			}
		}
	}
	info.Liste.Format = 1
	data, err := json.MarshalIndent(info.Liste, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(ordner, TempVorsatz+"liste-*"+TempNachsatz)
	if err != nil {
		return fmt.Errorf("%s: %w", ListeName, err)
	}
	name := tmp.Name()
	_, werr := tmp.Write(append(data, '\n'))
	if werr == nil {
		werr = tmp.Sync()
	}
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(name)
		return fmt.Errorf("%s: %w", ListeName, werr)
	}
	if err := v.rename(name, pfad); err != nil {
		os.Remove(name)
		return fmt.Errorf("%s: %w", ListeName, err)
	}
	info.Kaputt, info.Vorhanden = false, true
	return nil
}
