package app

// Einstellungen, die für den ganzen PC gelten (nicht je Gruppe): Home()/
// einstellungen.json, im selben Datenordner wie aktiv.json und control.json.
// Die Datei enthält nur, was vom Standard abweicht; fehlt sie oder ist sie
// unlesbar, gilt der Standard. Heute: „Minecraft-Launcher beim Klick öffnen“
// (Standard an) und die zuletzt gesehene Version der Neuigkeiten.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/changelog"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

const pcDatei = "einstellungen.json"

// pcMu schützt einstellungen.json (Lesen aus Tray, Fenster und Play).
var pcMu sync.Mutex

type pcEinstellung struct {
	// LauncherAus: wanderwelt öffnet den Minecraft-Launcher nirgends von
	// selbst. Umgekehrt benannt, damit der Nullwert der Standard ist.
	LauncherAus bool `json:"launcher_aus,omitempty"`
	// NeuigkeitenGesehen: die neueste Version, deren Neuigkeiten dieser PC im
	// Fenster geöffnet hat („0.1.11“; leer: noch nie). Daran hängt der Punkt am
	// Reiter „Neuigkeiten“ nach einem Update.
	NeuigkeitenGesehen string `json:"neuigkeiten_gesehen,omitempty"`
	// Launcher und Profil für die Client-Mods (clientwahl.go): Launcher
	// ("standard", "modrinth", "laby"), Profil-ID, zuletzt bekannter Name und
	// Mods-Ordner des Profils. Leer: nichts gewählt.
	ClientLauncher   string `json:"client_launcher,omitempty"`
	ClientProfil     string `json:"client_profil,omitempty"`
	ClientProfilName string `json:"client_profil_name,omitempty"`
	ClientModsOrdner string `json:"client_mods_ordner,omitempty"`
	// ClientModsGewaehlt: die Katalog-IDs der Client-Mods mit Haken (clientmods.go).
	// nil (Schlüssel fehlt): noch nie gewählt, es gelten die Voreinstellungen des
	// Katalogs; eine leere Liste heißt „nichts gewählt“.
	ClientModsGewaehlt *[]string `json:"client_mods_gewaehlt,omitempty"`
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

// neuigkeitenGesehen: die zuletzt gesehene Version (leer: noch nie oder Datei
// unlesbar).
func neuigkeitenGesehen() string {
	pcMu.Lock()
	defer pcMu.Unlock()
	e, err := ladePC()
	if err != nil {
		return ""
	}
	return e.NeuigkeitenGesehen
}

// setNeuigkeitenGesehen merkt, dass die Neuigkeiten bis v gesehen sind. Es
// geht nur nach vorn: eine ältere oder keine Versionsnummer (der Wert kommt
// über die lokale Steuerung) ändert nichts. Eine verdorbene Datei wird dabei
// ersetzt.
func setNeuigkeitenGesehen(v string) error {
	neu, ok := changelog.ParseNummer(v)
	if !ok {
		return fmt.Errorf("%q ist keine Version", v)
	}
	pcMu.Lock()
	defer pcMu.Unlock()
	e, err := ladePC()
	if err != nil {
		e = pcEinstellung{}
	}
	if alt, ok := changelog.ParseNummer(e.NeuigkeitenGesehen); ok && alt.Vergleiche(neu) >= 0 {
		return nil
	}
	e.NeuigkeitenGesehen = v
	return speicherePC(e)
}
