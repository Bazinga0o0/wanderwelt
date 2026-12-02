package modlib

import (
	"os"
	"path/filepath"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// AusstehendeAnwenden versucht die gemerkten Änderungen an zuvor gesperrten
// Dateien (Ausschalten, Einschalten, Entfernen: lokal und schon bestätigt)
// noch einmal. Was weiter gesperrt ist, bleibt gemerkt; was nicht mehr passt
// (Datei weg, nicht mehr eigen), wird vergessen. Läuft gerade eine Änderung
// oder ist der Ordner nicht benutzbar, geschieht nichts.
func (v *Verwalter) AusstehendeAnwenden(ordner string) []AktionErgebnis {
	if !v.anwende.TryLock() {
		return nil
	}
	defer v.anwende.Unlock()
	ordner = filepath.Clean(ordner)
	if PruefeOrdner(ordner) != nil {
		return nil
	}
	info := LeseListe(ordner)
	if len(info.Liste.Ausstehend) == 0 || info.Kaputt {
		return nil
	}
	r := &lauf{v: v, ordner: ordner, info: info, idx: map[string]*api.ClientMod{}}
	var out []AktionErgebnis
	offen := append([]Ausstehend(nil), info.Liste.Ausstehend...)
	r.info.Liste.Ausstehend = nil
	for _, a := range offen {
		ae := AktionErgebnis{Aktion: Aktion{Art: a.Art, ID: a.ID, Name: a.ID, Von: a.Datei}}
		l := r.info.Liste.eintrag(a.ID)
		if l == nil || l.Modus != ModusEigen || !gleich(l.Datei, a.Datei) {
			continue // überholt
		}
		an, aus := filepath.Join(ordner, l.Datei), filepath.Join(ordner, l.Datei+AusEndung)
		var err error
		switch a.Art {
		case AktionAusschalten:
			if !existiert(an) {
				continue
			}
			if existiert(aus) {
				continue
			}
			if err = r.pruefeEigen(a.ID, an); err == nil {
				err = v.rename(an, aus)
			}
		case AktionEinschalten:
			if !existiert(aus) || existiert(an) {
				continue
			}
			if err = r.pruefeEigen(a.ID, aus); err == nil {
				err = v.rename(aus, an)
			}
		case AktionEntfernen:
			if !existiert(an) && !existiert(aus) {
				r.info.Liste.entferne(a.ID)
				continue
			}
			if err = r.entferneEigene(a.ID, l.Datei); err == nil {
				r.info.Liste.entferne(a.ID)
			}
		}
		switch {
		case err == nil:
			ae.Ok, ae.Text = true, "nachgeholt: "+a.Art
		case istGesperrt(err):
			ae.Gesperrt, ae.Text = true, "weiter gesperrt"
			r.info.Liste.merkeAusstehend(a)
		default:
			ae.Text = err.Error()
		}
		out = append(out, ae)
	}
	if err := r.schreibe(); err != nil {
		out = append(out, AktionErgebnis{Text: err.Error()})
	}
	return out
}

func existiert(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode().IsRegular()
}
