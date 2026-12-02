package lod

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// cache hält zusammengesetzte Regionsdateien auf der Platte. Schlüssel ist der
// SHA-256 der ganzen Regionsdatei (FileEntry.SHA256): Inhalt und Name gehören
// untrennbar zusammen, ein Eintrag wird nie ungültig, nur überflüssig, wenn
// kein Stand ihn mehr nennt (behalte). Dateien heißen <sha256>.mca; angefangene
// heißen .tmp-* und werden erst nach dem fertigen Schreiben umbenannt.
//
// Die Größe ist begrenzt (max): Beim Einfügen und Freigeben fliegen die am
// längsten unbenutzten Einträge ohne Leser raus. Ein Eintrag mit Leser bleibt
// stehen (refs > 0); wird er überflüssig oder die Grenze überschritten, geht
// er beim Schließen des letzten Lesers.
type cache struct {
	dir string
	max int64
	log *slog.Logger
	now func() time.Time

	mu     sync.Mutex
	e      map[string]*eintrag
	total  int64
	flight map[string]*bau
}

type eintrag struct {
	size  int64
	used  time.Time
	refs  int
	stale bool // kein Stand nennt die Region mehr
}

// bau ist ein laufendes Zusammensetzen; Wartende bekommen sein Ergebnis.
type bau struct {
	done chan struct{}
	err  error
}

const (
	cacheSuffix = ".mca"
	tmpPrefix   = ".tmp-"
)

// validKey: genau ein SHA-256 in Kleinbuchstaben (nie ein Pfad).
func validKey(k string) bool {
	if len(k) != 64 {
		return false
	}
	for i := 0; i < len(k); i++ {
		if c := k[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// neuerCache legt den Ordner an, räumt angefangene Dateien weg und liest die
// vorhandenen Einträge (Zeit = Änderungszeit der Datei).
func neuerCache(dir string, max int64, log *slog.Logger, now func() time.Time) (*cache, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("lod: %w", err)
	}
	c := &cache{dir: dir, max: max, log: log, now: now, e: map[string]*eintrag{}, flight: map[string]*bau{}}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("lod: %w", err)
	}
	for _, e := range ents {
		name := e.Name()
		switch key, isMca := strings.CutSuffix(name, cacheSuffix); {
		case strings.HasPrefix(name, tmpPrefix):
			os.Remove(filepath.Join(dir, name))
		case isMca && validKey(key) && e.Type().IsRegular():
			info, err := e.Info()
			if err != nil {
				continue
			}
			c.e[key] = &eintrag{size: info.Size(), used: info.ModTime(), stale: true}
			c.total += info.Size()
		}
	}
	c.mu.Lock()
	c.evictLocked()
	c.mu.Unlock()
	return c, nil
}

func (c *cache) path(key string) string { return filepath.Join(c.dir, key+cacheSuffix) }

// treffer ist eine geöffnete Cache-Datei; Close gibt sie frei.
type treffer struct {
	f      *os.File
	size   int64
	key    string
	c      *cache
	gebaut bool // gerade zusammengesetzt (kein Cache-Treffer)
	once   sync.Once
}

func (t *treffer) Close() {
	t.once.Do(func() {
		t.f.Close()
		t.c.release(t.key)
	})
}

func (c *cache) release(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.e[key]; e != nil {
		e.refs--
		if e.refs <= 0 && e.stale {
			c.dropLocked(key, e)
			return
		}
	}
	c.evictLocked()
}

// dropLocked löscht Eintrag und Datei (nur ohne Leser).
func (c *cache) dropLocked(key string, e *eintrag) {
	delete(c.e, key)
	c.total -= e.size
	if err := os.Remove(c.path(key)); err != nil && !errors.Is(err, os.ErrNotExist) {
		c.log.Warn("LOD: Cache-Datei nicht gelöscht", "err", err)
	}
}

// evictLocked wirft die am längsten unbenutzten Einträge ohne Leser raus, bis
// die Größe passt.
func (c *cache) evictLocked() {
	for c.total > c.max {
		var vk string
		var ve *eintrag
		for k, e := range c.e {
			if e.refs == 0 && (ve == nil || e.used.Before(ve.used)) {
				vk, ve = k, e
			}
		}
		if ve == nil {
			return // alles in Benutzung
		}
		c.dropLocked(vk, ve)
	}
}

// behalte markiert alle Einträge, die nicht in keep stehen, als überflüssig und
// löscht sie, soweit kein Leser sie hält (sonst beim Schließen). Ein Eintrag in
// keep ist wieder gültig.
func (c *cache) behalte(keep map[string]bool) (verworfen int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.e {
		if keep[k] {
			e.stale = false
			continue
		}
		e.stale = true
		if e.refs == 0 {
			c.dropLocked(k, e)
			verworfen++
		}
	}
	return verworfen
}

// belegung: Zahl der Einträge und ihre Bytes.
func (c *cache) belegung() (n int, bytes int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.e), c.total
}

// hole liefert die Datei zu key; fehlt sie, setzt build sie zusammen (nur ein
// Aufrufer je Schlüssel baut, die anderen warten). Das Bauen läuft nicht mit
// dem Kontext des Aufrufers, sondern mit dessen Werten und einer eigenen Frist:
// Geht der erste Anfrager weg, sollen die Wartenden nicht leer ausgehen.
func (c *cache) hole(ctx context.Context, key string, frist time.Duration, build func(context.Context, io.Writer) error) (*treffer, error) {
	if !validKey(key) {
		return nil, fmt.Errorf("lod: ungültiger Cache-Schlüssel")
	}
	for range 4 {
		c.mu.Lock()
		if e := c.e[key]; e != nil {
			f, err := os.Open(c.path(key))
			if err == nil {
				if fi, serr := f.Stat(); serr == nil && fi.Size() == e.size {
					e.refs++
					e.used, e.stale = c.now(), false
					c.mu.Unlock()
					return &treffer{f: f, size: e.size, key: key, c: c}, nil
				}
				f.Close()
			}
			// Datei weg oder Größe falsch: Eintrag vergessen und neu bauen.
			if e.refs == 0 {
				c.dropLocked(key, e)
			} else {
				c.mu.Unlock()
				return nil, errors.New("lod: Cache-Datei beschädigt")
			}
		}
		if fl := c.flight[key]; fl != nil {
			c.mu.Unlock()
			select {
			case <-fl.done:
				if fl.err != nil {
					return nil, fl.err
				}
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		fl := &bau{done: make(chan struct{})}
		c.flight[key] = fl
		c.mu.Unlock()

		t, err := c.baue(context.WithoutCancel(ctx), key, frist, build)

		c.mu.Lock()
		delete(c.flight, key)
		fl.err = err
		close(fl.done)
		c.mu.Unlock()
		return t, err
	}
	return nil, errors.New("lod: Cache-Eintrag nicht zu bekommen")
}

// baue setzt die Datei in .tmp-* zusammen, benennt sie um und trägt sie ein;
// der Aufrufer bekommt sie schon mit einem Leser (refs 1).
func (c *cache) baue(ctx context.Context, key string, frist time.Duration, build func(context.Context, io.Writer) error) (*treffer, error) {
	ctx, cancel := context.WithTimeout(ctx, frist)
	defer cancel()
	tmp, err := os.CreateTemp(c.dir, tmpPrefix+"*")
	if err != nil {
		return nil, fmt.Errorf("lod: Cache nicht beschreibbar: %w", err)
	}
	tmpName := tmp.Name()
	fail := func(err error) (*treffer, error) {
		tmp.Close()
		os.Remove(tmpName)
		return nil, err
	}
	if err := build(ctx, tmp); err != nil {
		return fail(err)
	}
	fi, err := tmp.Stat()
	if err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return nil, err
	}
	final := c.path(key)
	if err := os.Rename(tmpName, final); err != nil {
		os.Remove(tmpName)
		return nil, fmt.Errorf("lod: Cache-Datei nicht angelegt: %w", err)
	}
	f, err := os.Open(final)
	if err != nil {
		os.Remove(final)
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.e[key] = &eintrag{size: fi.Size(), used: c.now(), refs: 1}
	c.total += fi.Size()
	c.evictLocked()
	return &treffer{f: f, size: fi.Size(), key: key, c: c, gebaut: true}, nil
}
