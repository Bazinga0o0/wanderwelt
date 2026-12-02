package mcserver

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

// WeltIDDatei ist die Datei mit der Wanderwelt-Welt-ID im Weltordner (siehe
// mods/chatverlauf, WeltId.java: die Server-Mod liest sie und schickt die ID
// Clients mit passender Client-Mod). Sie liegt im Weltordner und wandert damit
// als normale Datei mit jedem Stand zum nächsten Host.
const WeltIDDatei = "wanderwelt-weltid.txt"

const (
	weltIDMin = 8
	weltIDMax = 64
)

// ValidWeltID: 8 bis 64 Zeichen aus A-Z a-z 0-9 - _ (derselbe Zeichensatz wie
// die Weltkennungen des Koordinators; ohne Pfad- und Steuerzeichen).
func ValidWeltID(s string) bool {
	if len(s) < weltIDMin || len(s) > weltIDMax {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// ensureWeltID legt <dir>/<level>/wanderwelt-weltid.txt an, wenn es sie noch
// nicht gibt, und ändert eine vorhandene Datei nie (auch eine unbrauchbare
// nicht: Die Server-Mod ignoriert sie dann, und ein Admin hat sie vielleicht
// absichtlich gesetzt). Der Inhalt ist hint (die Weltkennung des Stands beim
// Koordinator), wenn sie gültig ist, sonst 128 Bit Zufall als 32 Hex-Zeichen.
// Mit hint bleibt die ID gleich, auch wenn ein Host sie schrieb, aber stürzte,
// bevor sein Stand beim Koordinator ankam: Der nächste Host schreibt dieselbe.
// Geschrieben wird atomar (Temp-Datei, Umbenennen) und nur im Weltordner unter
// dir (Links aus dem Server-Ordner heraus werden nicht verfolgt). created:
// die Datei wurde jetzt angelegt.
func ensureWeltID(dir, level, hint string) (id string, created bool, err error) {
	world := filepath.Join(dir, level)
	target := filepath.Join(world, WeltIDDatei)

	if fi, err := os.Lstat(target); err == nil {
		if !fi.Mode().IsRegular() {
			return "", false, fmt.Errorf("%s: Ziel ist keine normale Datei (Ordner oder Link), nicht angefasst", WeltIDDatei)
		}
		return "", false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", false, fmt.Errorf("%s: %w", WeltIDDatei, err)
	}

	// Der Weltordner selbst darf kein Link nach draußen sein.
	if fi, err := os.Lstat(world); err == nil && !fi.IsDir() {
		return "", false, fmt.Errorf("%s: Weltordner ist ein Link oder kein Ordner, nicht angefasst", level)
	}
	if err := os.MkdirAll(world, 0o755); err != nil {
		return "", false, err
	}
	if err := insideDir(dir, world); err != nil {
		return "", false, err
	}

	id = hint
	if !ValidWeltID(id) {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", false, fmt.Errorf("Welt-ID: %w", err)
		}
		id = hex.EncodeToString(b[:])
	}
	if err := writeFileAtomic(target, []byte(id+"\n"), 0o644); err != nil {
		return "", false, err
	}
	return id, true, nil
}

// applyWeltID ruft ensureWeltID für den Serverstart auf; Fehler werden nur
// protokolliert (ohne Welt-ID fällt die Client-Mod auf ihr bisheriges Verhalten
// zurück, der Server startet trotzdem).
func applyWeltID(dir, level, hint string) {
	id, created, err := ensureWeltID(dir, level, hint)
	switch {
	case err != nil:
		log.Printf("mcserver: Welt-ID nicht eingetragen, der Server startet trotzdem: %v", err)
	case created:
		quelle := "zufällig erzeugt"
		if ValidWeltID(hint) && id == hint {
			quelle = "aus der Weltkennung des Stands"
		}
		log.Printf("mcserver: Welt-ID %s (%d Zeichen) in %s/%s eingetragen", quelle, len(id), level, WeltIDDatei)
	}
}
