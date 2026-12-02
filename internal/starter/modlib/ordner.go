package modlib

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Verwalter führt Lesen, Planen und Anwenden aus. Er hält den Cache für Hash
// und Jar-Info und sorgt dafür, dass nie zwei Änderungen zugleich laufen. Die
// Haken sind für Tests austauschbar (nil: die echte Funktion).
type Verwalter struct {
	// Cache: Hash und Jar-Info je Datei (nil: kein Merken).
	Cache *Cache
	// Holer lädt Dateien herunter (nil: Anwenden meldet einen Fehler bei
	// jedem Download; Lesen und Planen brauchen ihn nicht).
	Holer Holer
	// Rename, Remove, Link, Schlaf und Jetzt sind Haken für Tests
	// (Windows-Sperren, Zeit, Wartezeiten).
	Rename func(alt, neu string) error
	Remove func(pfad string) error
	Link   func(alt, neu string) error
	Schlaf func(ctx context.Context, d time.Duration) error
	Jetzt  func() time.Time
	// Versuche: Zahl der Download-Versuche je Datei (0: 3). Wartezeit vor dem
	// n-ten Wiederholen: 1 s, 3 s, 9 s … (über Schlaf).
	Versuche int
	// Stall: so lange darf ein Download keine Daten liefern (0: 60 s).
	Stall time.Duration

	lesen   sync.Mutex // eine Ordnerauswertung zugleich (der Cache ist nicht nebenläufig)
	anwende sync.Mutex // eine Änderung zugleich
}

// NeuerVerwalter erzeugt einen Verwalter mit eigenem Cache.
func NeuerVerwalter(h Holer) *Verwalter {
	return &Verwalter{Cache: &Cache{}, Holer: h}
}

func (v *Verwalter) rename(alt, neu string) error {
	if v.Rename != nil {
		return v.Rename(alt, neu)
	}
	return os.Rename(alt, neu)
}

func (v *Verwalter) remove(pfad string) error {
	if v.Remove != nil {
		return v.Remove(pfad)
	}
	return os.Remove(pfad)
}

func (v *Verwalter) jetzt() time.Time {
	if v.Jetzt != nil {
		return v.Jetzt()
	}
	return time.Now()
}

func (v *Verwalter) schlaf(ctx context.Context, d time.Duration) error {
	if v.Schlaf != nil {
		return v.Schlaf(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// PruefeOrdner prüft den Mods-Ordner: absolut, vorhanden, ein Ordner und
// kein Symlink und kein Verbindungspunkt (Junction) – über einen Link ließe
// sich Wanderwelt in einen anderen Ordner lenken. Ein Link weiter oben im
// Pfad (etwa ein umgeleitetes AppData) ist erlaubt: geprüft wird der Ordner
// selbst. Fehlt der Ordner, ist der Fehler ErrOrdner mit fs.ErrNotExist
// darin.
func PruefeOrdner(ordner string) error {
	if ordner == "" || !filepath.IsAbs(ordner) {
		return fmt.Errorf("%w: kein absoluter Pfad", ErrOrdner)
	}
	fi, err := os.Lstat(ordner)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %s gibt es nicht (der Ordner entsteht, wenn das Profil einmal gestartet wurde)", ErrOrdner, ordner)
	case err != nil:
		return fmt.Errorf("%w: %v", ErrOrdner, err)
	case istLink(fi.Mode()):
		return fmt.Errorf("%w: %s ist ein Link oder Verbindungspunkt; Wanderwelt schreibt dort nicht", ErrOrdner, ordner)
	case !fi.IsDir():
		return fmt.Errorf("%w: %s ist kein Ordner", ErrOrdner, ordner)
	}
	return nil
}

// istLink: Symlink oder Verbindungspunkt (unter Windows meldet Go einen
// Verbindungspunkt als ModeIrregular, einen Symlink als ModeSymlink).
func istLink(m os.FileMode) bool { return m&(os.ModeSymlink|os.ModeIrregular) != 0 }

// OrdnerFehlt: ein Fehler von PruefeOrdner, weil es den Ordner nicht gibt.
func OrdnerFehlt(err error) bool {
	return errors.Is(err, ErrOrdner) && strings.Contains(err.Error(), "gibt es nicht")
}

// Datei ist eine Mod-Datei im Ordner (*.jar oder *.jar.disabled).
type Datei struct {
	Name   string // wie im Ordner, auch mit .disabled
	Basis  string // ohne .disabled
	An     bool
	Pfad   string
	key    cacheKey
	Info   *JarInfo // nil: keine lesbare fabric.mod.json
	InfoFe string   // warum nicht lesbar
}

// Ordnerbild ist, was im Ordner liegt.
type Ordnerbild struct {
	Ordner  string
	Dateien []*Datei // alle *.jar und *.jar.disabled (normale Dateien)
	// Belegt: alle Namen im Ordner (klein geschrieben), auch Nicht-Jars,
	// Ordner und Links; für die Wahl eines freien Dateinamens.
	Belegt map[string]bool
	Viele  bool // mehr als maxDateienImOrdner Einträge: nicht alles gelesen
}

func (b *Ordnerbild) beleg(name string) bool { return b.Belegt[strings.ToLower(name)] }

// datei sucht eine Datei nach Basisname: zuerst die aktive, dann die
// ausgeschaltete.
func (b *Ordnerbild) datei(basis string) *Datei {
	var aus *Datei
	for _, d := range b.Dateien {
		if gleich(d.Basis, basis) {
			if d.An {
				return d
			}
			aus = d
		}
	}
	return aus
}

// leseOrdner liest den Ordner (ohne zu hashen; die Jar-Infos werden mit dem
// Cache gelesen). Der Ordner muss geprüft sein. Aufrufer hält v.lesen.
func (v *Verwalter) leseOrdner(ctx context.Context, ordner string) (*Ordnerbild, error) {
	eintraege, err := os.ReadDir(ordner)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrOrdner, err)
	}
	b := &Ordnerbild{Ordner: ordner, Belegt: map[string]bool{}}
	for i, e := range eintraege {
		if i >= maxDateienImOrdner {
			b.Viele = true
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := e.Name()
		b.Belegt[strings.ToLower(name)] = true
		basis, an, ok := jarName(name)
		if !ok || e.IsDir() {
			continue
		}
		fi, err := e.Info() // Lstat-Sicht: ein Link bleibt ein Link
		if err != nil || !fi.Mode().IsRegular() {
			continue // Links und Sonderdateien fasst Wanderwelt nie an
		}
		d := &Datei{Name: name, Basis: basis, An: an, Pfad: filepath.Join(ordner, name),
			key: cacheKey{pfad: filepath.Join(ordner, name), groesse: fi.Size(), zeit: fi.ModTime()}}
		if info, err := v.Cache.jarInfo(d.key); err == nil {
			d.Info = &info
		} else {
			d.InfoFe = err.Error()
		}
		b.Dateien = append(b.Dateien, d)
	}
	return b, nil
}

// jarName zerlegt "x.jar" und "x.jar.disabled" (Endungen ohne Groß-/
// Kleinschreibung).
func jarName(name string) (basis string, an, ok bool) {
	l := strings.ToLower(name)
	switch {
	case strings.HasSuffix(l, ".jar"):
		return name, true, len(name) > 4
	case strings.HasSuffix(l, ".jar"+AusEndung):
		return name[:len(name)-len(AusEndung)], false, len(name) > 4+len(AusEndung)
	}
	return "", false, false
}

func (v *Verwalter) hashVon(d *Datei) (string, error) { return v.Cache.hash(d.key) }
