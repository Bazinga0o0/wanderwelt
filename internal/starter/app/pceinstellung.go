package app

// Einstellungen, die für den ganzen PC gelten (nicht je Gruppe): Home()/
// einstellungen.json, im selben Datenordner wie aktiv.json und control.json.
// Die Datei enthält nur, was vom Standard abweicht; fehlt sie oder ist sie
// unlesbar, gilt der Standard. Heute: „Minecraft-Launcher beim Klick öffnen“
// (Standard an).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

const pcDatei = "einstellungen.json"

// pcMu schützt einstellungen.json (Lesen aus Tray, Fenster und Play).
var pcMu sync.Mutex

type pcEinstellung struct {
	// LauncherAus: wanderwelt öffnet den Minecraft-Launcher nirgends von
	// selbst. Umgekehrt benannt, damit der Nullwert der Standard ist.
	LauncherAus bool `json:"launcher_aus,omitempty"`
}

func pcPfad() string { return filepath.Join(group.Home(), pcDatei) }

func ladePC() (pcEinstellung, error) {
	var e pcEinstellung
	data, err := os.ReadFile(pcPfad())
	if errors.Is(err, fs.ErrNotExist) {
		return e, nil
	}
	if err != nil {
		return e, err
	}
	if err := json.Unmarshal(data, &e); err != nil {
		return pcEinstellung{}, fmt.Errorf("%s: %w", pcPfad(), err)
	}
	return e, nil
}

func speicherePC(e pcEinstellung) error {
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	dir := group.Home()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, pcDatei+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(append(data, '\n'))
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(name)
		return werr
	}
	if err := os.Rename(name, pcPfad()); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// launcherOeffnenAn: „Minecraft-Launcher beim Klick öffnen“ (Standard an;
// auch bei unlesbarer Datei).
func launcherOeffnenAn() bool {
	pcMu.Lock()
	defer pcMu.Unlock()
	e, err := ladePC()
	return err != nil || !e.LauncherAus
}

// setLauncherOeffnen schaltet die Einstellung; eine verdorbene Datei wird
// dabei ersetzt.
func setLauncherOeffnen(an bool) error {
	pcMu.Lock()
	defer pcMu.Unlock()
	e, err := ladePC()
	if err != nil {
		e = pcEinstellung{}
	}
	e.LauncherAus = !an
	return speicherePC(e)
}
