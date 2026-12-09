package mcserver

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// c2meConfigPath ist die Konfig-Datei von C2ME, relativ zum Server-Ordner.
const c2meConfigPath = "config/c2me.toml"

// c2meConfigVersion ist die Fassung der Datei, die C2ME erwartet
// (ConfigSystem.CURRENT_CONFIG_VERSION). Steht dort eine andere, setzt C2ME
// die ganze Datei zurück.
const c2meConfigVersion = 3

var (
	c2meVersionZeile = regexp.MustCompile(`(?m)^version[ \t]*=[ \t]*` + strconv.Itoa(c2meConfigVersion) + `[ \t]*(#[^\r\n]*)?\r?$`)
	c2meThreadsZeile = regexp.MustCompile(`(?m)^globalExecutorParallelism[ \t]*=[^\r\n]*`)
)

// applyC2MEConfig trägt die Thread-Zahl aus dem Leistungsprofil als
// globalExecutorParallelism in config/c2me.toml ein. Ohne Eintrag nimmt C2ME
// auf einem dedizierten Server fast alle Kerne und weiß nicht, dass auf dem
// Host-PC meist auch das eigene Minecraft läuft. Alle anderen Einträge
// bleiben, wie sie sind (meist "default"); fehlt die Datei oder hat sie eine
// andere Fassung, entsteht sie mit nur version und diesem Schlüssel, den Rest
// ergänzt C2ME beim Start. Ist C2ME im Profil aus, wird nichts angefasst.
func applyC2MEConfig(dir string, p api.Profile) error {
	if !p.C2ME {
		return nil
	}
	wert := `"default"`
	if p.C2METhreads >= 1 {
		wert = strconv.Itoa(p.C2METhreads)
	}
	zeile := []byte("globalExecutorParallelism = " + wert)
	target := filepath.Join(dir, filepath.FromSlash(c2meConfigPath))

	old, err := readLimited(target)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", c2meConfigPath, err)
	}
	var data []byte
	switch {
	case old == nil || !c2meVersionZeile.Match(old):
		data = fmt.Appendf(nil, "version = %d\n%s\n", c2meConfigVersion, zeile)
	case c2meThreadsZeile.Match(old):
		data = c2meThreadsZeile.ReplaceAllLiteral(old, zeile)
	default:
		// Hinter die version-Zeile: Schlüssel oben in TOML gehören vor die
		// erste [Tabelle].
		ende := c2meVersionZeile.FindIndex(old)[1]
		nl := []byte("\n")
		if ende > 0 && old[ende-1] == '\r' {
			ende-- // Zeile endet auf \r\n: davor einfügen
			nl = []byte("\r\n")
		}
		data = append(append(append(append([]byte{}, old[:ende]...), nl...), zeile...), old[ende:]...)
	}
	if bytes.Equal(old, data) {
		return nil
	}

	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	if err := insideDir(dir, parent); err != nil {
		return err
	}
	if err := writeFileAtomic(target, data, 0o644); err != nil {
		return err
	}
	log.Printf("mcserver: C2ME-Threads %s in %s eingetragen", wert, c2meConfigPath)
	return nil
}
