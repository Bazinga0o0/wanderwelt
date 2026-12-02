// Package modlib verwaltet die Client-Mods von Wanderwelt im Mods-Ordner eines
// Launcher-Profils (Reiter „Client-Mods“): Zustand lesen, Plan erstellen,
// Plan ausführen. Das Paket hat keine Oberfläche und kennt keinen Launcher:
// es bekommt den Mods-Ordner und den Katalog (api.ClientMod).
//
// Grundsätze (Entscheidungen des Nutzers, 2026-12-01):
//
//   - Wanderwelt fasst im Mods-Ordner nur die eigenen Mods an. Was eigen ist,
//     steht in der Verwaltungsliste .wanderwelt-mods.json im selben Ordner
//     (Katalog-ID, Fabric-Mod-ID, Version, SHA-512, Dateiname, Modus, Zeit);
//     eine Datei gilt nur als eigen, wenn Liste UND Inhalt (Hash) zusammenpassen.
//   - Namenskonflikt (gleicher Dateiname, anderer Inhalt): die eigene Datei
//     bekommt das Suffix _wanderwelt vor „.jar“. Gleicher Hash (die Datei ist
//     schon da): das Original bleibt, nichts Zweites wird angelegt, die Mod
//     gilt als „mitgenutzt“ und wird nie angefasst (weder ausgeschaltet noch
//     entfernt).
//   - Zwei Jars derselben Fabric-Mod-ID starten nicht: Liegt eine andere
//     Version im Ordner, legt Wanderwelt seine nicht dazu („andere Version
//     vorhanden“).
//   - Ausschalten heißt „<name>.jar“ in „<name>.jar.disabled“ umbenennen
//     (Konvention der Modrinth App; Fabric ignoriert die Datei).
//   - Ist eine Datei gesperrt (Minecraft läuft), merkt sich Wanderwelt die
//     Änderung und wendet sie später an (Liste „ausstehend“); nie eine halb
//     geschriebene Datei: geschrieben wird in .wanderwelt-*.tmp im selben
//     Ordner, geprüft und erst dann atomar umbenannt.
//
// Nichts wird ohne Rückfrage geändert: Plan (Planen) hat keine Nebenwirkung
// und nennt jede Datei, die Anwenden anfassen würde.
package modlib

import (
	"errors"
	"strings"
	"time"
)

// Namen im Mods-Ordner.
const (
	// ListeName ist die Verwaltungsliste.
	ListeName = ".wanderwelt-mods.json"
	// TempVorsatz und TempNachsatz begrenzen die Namen der Temp-Dateien
	// (.wanderwelt-<zufall>.tmp); nur solche legt Wanderwelt zusätzlich an.
	TempVorsatz  = ".wanderwelt-"
	TempNachsatz = ".tmp"
	// AusEndung hängt an „x.jar“, wenn die Mod ausgeschaltet ist.
	AusEndung = ".disabled"
	// UmbenennSuffix steht bei einem Namenskonflikt vor „.jar“.
	UmbenennSuffix = "_wanderwelt"
)

// Zustände eines Katalogeintrags (EintragZustand.Status).
const (
	// StatusNichtInstalliert: weder Wanderwelt noch jemand sonst hat die Mod
	// im Ordner (aktiv).
	StatusNichtInstalliert = "nicht_installiert"
	// StatusEigen: Wanderwelt hat sie installiert (EintragZustand.An sagt, ob
	// sie an oder aus ist), und sie entspricht dem Katalog.
	StatusEigen = "eigen"
	// StatusUpdate: wie eigen, aber der Katalog nennt eine andere Datei
	// (anderer Hash, meist neuere Version).
	StatusUpdate = "update"
	// StatusMitgenutzt: die Datei war schon da (Original, gleicher Hash wie
	// im Katalog); sie gehört dem Nutzer und wird nie angefasst.
	StatusMitgenutzt = "mitgenutzt"
	// StatusAndereVersion: im Ordner liegt eine andere Version derselben Mod;
	// Wanderwelt legt seine nicht dazu.
	StatusAndereVersion = "andere_version"
	// StatusNichtVerfuegbar: der Eintrag lässt sich nicht installieren
	// (kein Hash, falsche Minecraft-Version); Grund steht dabei.
	StatusNichtVerfuegbar = "nicht_verfuegbar"
)

// Arten einer Aktion im Plan.
const (
	AktionInstallieren  = "installieren"
	AktionAktualisieren = "aktualisieren"
	AktionAusschalten   = "ausschalten"
	AktionEinschalten   = "einschalten"
	AktionEntfernen     = "entfernen"
	AktionMitnutzen     = "mitnutzen" // nur Eintrag in der Liste, keine Datei wird angefasst
	AktionVergessen     = "vergessen" // mitgenutzte Mod aus der Liste nehmen, die Datei bleibt
)

// Modi in der Verwaltungsliste.
const (
	ModusEigen      = "eigen"
	ModusMitgenutzt = "mitgenutzt"
)

// Grenzen, die ein Test senken kann.
var (
	maxJarBytes     int64 = 512 << 20 // größer ist keine Mod-Datei, die geprüft wird
	maxModJSONBytes int64 = 1 << 20   // fabric.mod.json
)

// Grenzen.
const (
	maxListeBytes      = 1 << 20
	maxZipEintraege    = 100_000
	maxDateienImOrdner = 5000
	maxAusstehend      = 64
	maxListeEintraege  = 200
	umbenennVersuche   = 9
	veralteteTemp      = 24 * time.Hour // ältere .wanderwelt-*.tmp räumt Anwenden weg
)

// Fehler.
var (
	// ErrOrdner: der Mods-Ordner ist nicht benutzbar (fehlt, ist kein Ordner
	// oder ein Link/Verbindungspunkt).
	ErrOrdner = errors.New("Mods-Ordner nicht benutzbar")
	// ErrPlanGeaendert: der Ordner oder der Katalog hat sich seit dem Plan
	// geändert; ein neuer Plan ist nötig.
	ErrPlanGeaendert = errors.New("Der Mods-Ordner hat sich seit der Rückfrage geändert")
	// ErrBeschaeftigt: Es läuft schon eine Aktion.
	ErrBeschaeftigt = errors.New("Es läuft schon eine Änderung der Client-Mods")
	// ErrGesperrt: die Datei ist gesperrt (Minecraft läuft) oder lässt sich
	// nicht ändern.
	ErrGesperrt = errors.New("Datei ist gesperrt")
	// ErrDauerhaft: ein neuer Versuch mit demselben Eintrag hilft nicht
	// (Hash oder Größe falsch, Datei fehlt beim Anbieter).
	ErrDauerhaft = errors.New("dauerhafter Fehler")
)

// Dauerhaft markiert err als Fehler, den ein neuer Versuch nicht behebt
// (der Download wird nicht wiederholt).
func Dauerhaft(err error) error {
	if err == nil {
		return nil
	}
	return &dauerhaftFehler{err}
}

type dauerhaftFehler struct{ err error }

func (e *dauerhaftFehler) Error() string        { return e.err.Error() }
func (e *dauerhaftFehler) Unwrap() error        { return e.err }
func (e *dauerhaftFehler) Is(target error) bool { return target == ErrDauerhaft }

// istGesperrt: err heißt „Datei gesperrt“ (Sperre durch ein anderes
// Programm; unter Windows auch verweigerter Zugriff).
func istGesperrt(err error) bool {
	return err != nil && (errors.Is(err, ErrGesperrt) || systemGesperrt(err))
}

// gleich vergleicht Dateinamen ohne Groß-/Kleinschreibung (Windows).
func gleich(a, b string) bool { return strings.EqualFold(a, b) }
