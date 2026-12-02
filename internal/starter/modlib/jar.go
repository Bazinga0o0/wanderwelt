package modlib

import (
	"archive/zip"
	"bytes"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// JarInfo ist, was aus der fabric.mod.json einer Jar-Datei gelesen wird.
type JarInfo struct {
	ModID   string
	Version string
	Name    string
}

// LiesJar liest die fabric.mod.json aus der Jar-Datei pfad (nur Lesen). Die
// Datei wird nie entpackt: Es wird genau ein Eintrag mit dem Namen
// "fabric.mod.json" gelesen (Pfadtricks in anderen Einträgen spielen keine
// Rolle). Grenzen gegen kaputte und böswillige Dateien: Jar höchstens
// maxJarBytes, höchstens maxZipEintraege Einträge, die fabric.mod.json
// höchstens maxModJSONBytes (angegebene und tatsächlich gelesene Größe),
// nur einmal vorhanden.
func LiesJar(pfad string) (JarInfo, error) {
	f, err := os.Open(pfad)
	if err != nil {
		return JarInfo{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return JarInfo{}, err
	}
	if !fi.Mode().IsRegular() {
		return JarInfo{}, errors.New("keine normale Datei")
	}
	if fi.Size() > maxJarBytes {
		return JarInfo{}, fmt.Errorf("Datei größer als %d MiB", maxJarBytes>>20)
	}
	zr, err := zip.NewReader(f, fi.Size())
	if err != nil {
		return JarInfo{}, fmt.Errorf("kein gültiges Zip/Jar: %w", err)
	}
	if len(zr.File) > maxZipEintraege {
		return JarInfo{}, fmt.Errorf("mehr als %d Einträge", maxZipEintraege)
	}
	var ziel *zip.File
	for _, e := range zr.File {
		if e.Name != "fabric.mod.json" {
			continue
		}
		if ziel != nil {
			return JarInfo{}, errors.New("fabric.mod.json kommt mehrfach vor")
		}
		ziel = e
	}
	if ziel == nil {
		return JarInfo{}, errors.New("keine fabric.mod.json (keine Fabric-Mod)")
	}
	if ziel.UncompressedSize64 > uint64(maxModJSONBytes) {
		return JarInfo{}, errors.New("fabric.mod.json ist zu groß")
	}
	rc, err := ziel.Open()
	if err != nil {
		return JarInfo{}, fmt.Errorf("fabric.mod.json nicht lesbar: %w", err)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxModJSONBytes+1))
	if err != nil {
		return JarInfo{}, fmt.Errorf("fabric.mod.json nicht lesbar: %w", err)
	}
	if int64(len(data)) > maxModJSONBytes {
		return JarInfo{}, errors.New("fabric.mod.json ist zu groß")
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var m struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Name    string `json:"name"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return JarInfo{}, fmt.Errorf("fabric.mod.json ungültig: %w", err)
	}
	if !gueltigeModID(m.ID) {
		return JarInfo{}, fmt.Errorf("fabric.mod.json: ungültige Mod-ID %q", kurz(m.ID))
	}
	return JarInfo{ModID: m.ID, Version: kurz(m.Version), Name: kurz(m.Name)}, nil
}

// gueltigeModID: die Regel von Fabric (2–64 Zeichen a-z 0-9 - _, beginnt mit
// einem Buchstaben).
func gueltigeModID(id string) bool {
	if len(id) < 2 || len(id) > 64 || id[0] < 'a' || id[0] > 'z' {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !('a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// kurz kürzt Text aus fremden Dateien für Anzeige und Log und entfernt
// Steuerzeichen.
func kurz(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "?")
	}
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 80 {
		return string(r[:80]) + "…"
	}
	return s
}

// HashDatei bildet den SHA-512 (Hex, klein) der Datei pfad (höchstens
// maxJarBytes).
func HashDatei(pfad string) (string, error) {
	f, err := os.Open(pfad)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxJarBytes {
		return "", errors.New("keine normale Datei oder zu groß")
	}
	h := sha512.New()
	if _, err := io.Copy(h, io.LimitReader(f, maxJarBytes+1)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Cache merkt sich Hash und Jar-Info je Datei (Name, Größe, Änderungszeit),
// damit ein erneutes Einlesen großer Ordner nicht jede Jar neu hasht. Der
// Nullwert ist benutzbar; nil ist erlaubt (dann ohne Merken).
type Cache struct {
	mu sync.Mutex
	m  map[cacheKey]*cacheWert
}

type cacheKey struct {
	pfad    string
	groesse int64
	zeit    time.Time
}

type cacheWert struct {
	hash    string
	hashErr error
	info    *JarInfo
	infoErr error
	hatInfo bool
}

func (c *Cache) eintrag(k cacheKey) *cacheWert {
	if c == nil {
		return &cacheWert{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[cacheKey]*cacheWert{}
	}
	if len(c.m) > 2000 {
		clear(c.m)
	}
	w := c.m[k]
	if w == nil {
		w = &cacheWert{}
		c.m[k] = w
	}
	return w
}

// jarInfo und hash lesen mit Cache. Der Aufrufer ruft sie nur nacheinander
// auf (kein gleichzeitiger Zugriff auf denselben Wert).
func (c *Cache) jarInfo(k cacheKey) (JarInfo, error) {
	w := c.eintrag(k)
	if !w.hatInfo {
		info, err := LiesJar(k.pfad)
		w.hatInfo, w.infoErr = true, err
		if err == nil {
			w.info = &info
		}
	}
	if w.infoErr != nil {
		return JarInfo{}, w.infoErr
	}
	return *w.info, nil
}

func (c *Cache) hash(k cacheKey) (string, error) {
	w := c.eintrag(k)
	if w.hash == "" && w.hashErr == nil {
		w.hash, w.hashErr = HashDatei(k.pfad)
	}
	return w.hash, w.hashErr
}
