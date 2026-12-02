package lodproxy

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

// DateiName ist der Name der Datei, in der der Starter der Mod Port und
// Geheimnis des Weiterleiters nennt (in group.Home()).
const DateiName = "lodsync-starter.json"

// DateiVersion ist die Formatversion der Datei.
const DateiVersion = 1

// DateiGruppe ist eine Gruppe in der Datei: die Minecraft-Adresse, mit der
// gespielt wird, und ein Anzeigename.
type DateiGruppe struct {
	Adresse string `json:"adresse"`
	Name    string `json:"name"`
}

// Datei ist der Inhalt von lodsync-starter.json. Die Datei enthält das
// Geheimnis des Weiterleiters und ist deshalb nur für das eigene Konto
// lesbar. Laeuft false (beim sauberen Beenden, falls die Datei sich nicht
// löschen lässt): ungültig, ohne Port und Geheimnis.
type Datei struct {
	Version int           `json:"version"`
	Laeuft  bool          `json:"laeuft"`
	Port    int           `json:"port"`
	Token   string        `json:"token"`
	PID     int           `json:"pid"`
	Gruppen []DateiGruppe `json:"gruppen"`
}

// DateiPfad ist der Ort der Datei im Datenverzeichnis des Starters.
func DateiPfad() string { return filepath.Join(group.Home(), DateiName) }

// dateiSchreiber schreibt die Datei atomar und merkt sich, was zuletzt
// geschrieben wurde (unveränderter Inhalt wird nicht neu geschrieben).
type dateiSchreiber struct {
	pfad string
	// entferne löscht die Datei (Standard os.Remove; Tests ersetzen es).
	entferne func(string) error

	mu      sync.Mutex
	zuletzt []byte
	weg     bool // schon entfernt/ungültig: nichts mehr schreiben
}

func (s *dateiSchreiber) schreiben(d Datei) error {
	if d.Gruppen == nil {
		d.Gruppen = []DateiGruppe{}
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.weg || string(data) == string(s.zuletzt) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.pfad), 0o700); err != nil {
		return err
	}
	if err := group.WritePrivateFile(s.pfad, data); err != nil {
		return err
	}
	s.zuletzt = data
	return nil
}

// entfernen löscht die Datei; gelingt das nicht, wird sie als ungültig
// markiert (laeuft false, ohne Port, Geheimnis und Gruppen). Danach schreibt
// dieser Schreiber nichts mehr.
func (s *dateiSchreiber) entfernen(pid int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.weg = true
	rm := s.entferne
	if rm == nil {
		rm = os.Remove
	}
	err := rm(s.pfad)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	data, merr := json.Marshal(Datei{Version: DateiVersion, Laeuft: false, PID: pid, Gruppen: []DateiGruppe{}})
	if merr != nil {
		return merr
	}
	if werr := group.WritePrivateFile(s.pfad, append(data, '\n')); werr != nil {
		return errors.Join(err, werr)
	}
	return nil
}
