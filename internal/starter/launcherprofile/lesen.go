package launcherprofile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// maxJSON begrenzt die Größe einer gelesenen JSON-Datei. launcher_profiles.json
// trägt Profilsymbole als Base64 und wird einige MB groß; mehr ist kaputt.
const maxJSON = 64 << 20

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// leseJSON liest eine JSON-Datei (mit oder ohne BOM) in ziel. Felder, die ziel
// nicht kennt, werden verworfen.
func leseJSON(pfad string, ziel any) error {
	f, err := os.Open(pfad)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxJSON+1))
	if err != nil {
		return err
	}
	if len(b) > maxJSON {
		return errTooLarge
	}
	return json.Unmarshal(bytes.TrimPrefix(b, utf8BOM), ziel)
}

var errTooLarge = errors.New("Datei zu groß")

// fehlt: Die Datei oder der Ordner gibt es nicht.
func fehlt(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// fehlerText beschreibt einen Lesefehler kurz und ohne Pfade (die enthalten
// den Benutzernamen).
func fehlerText(err error) string {
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case fehlt(err):
		return "fehlt"
	case errors.Is(err, fs.ErrPermission):
		return "kein Zugriff"
	case errors.As(err, &syn), errors.As(err, &typ), errors.Is(err, io.ErrUnexpectedEOF):
		return "ungültiges JSON"
	case errors.Is(err, errTooLarge):
		return "zu groß"
	}
	return "nicht lesbar"
}

// dateiHinweis formuliert den Hinweis zu einer nicht lesbaren Datei.
func dateiHinweis(name string, err error) string {
	return fmt.Sprintf("%s: %s", name, fehlerText(err))
}

// istOrdner: pfad ist ein vorhandener Ordner.
func istOrdner(pfad string) bool {
	fi, err := os.Stat(pfad)
	return err == nil && fi.IsDir()
}

// istDatei: pfad ist eine vorhandene Datei.
func istDatei(pfad string) bool {
	fi, err := os.Stat(pfad)
	return err == nil && fi.Mode().IsRegular()
}
