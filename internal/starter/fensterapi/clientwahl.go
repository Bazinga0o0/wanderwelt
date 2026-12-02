package fensterapi

import (
	"context"
	"time"
)

// Wahl von Launcher und Profil für die Client-Mods (Einstellungen › Client).
//
//	GET  /v1/clientprofile[?neu=1] → ClientErkennung (JSON): die erkannten
//	                                 Launcher mit ihren Profilen
//	POST /v1/clientwahl            = {"launcher": …, "profil": …} → ClientWahl
//	POST /v1/fabricinstall         (ohne Körper) → FabricErgebnis
//	POST /v1/clientordner          (ohne Körper): Mods-Ordner des gewählten
//	                                 Profils im Explorer öffnen
//
// Der Zustand trägt die gespeicherte Wahl samt Ergebnis der letzten Prüfung
// (Zustand.ClientWahl); die Erkennung selbst (Modrinth-Datenbank lesen kann
// dauern) läuft nur auf Abruf und im Hintergrund beim Start der Instanz.

// Launcher-Namen in ClientWahl.Launcher und ClientLauncher.Launcher.
const (
	LauncherStandard = "standard"
	LauncherModrinth = "modrinth"
	LauncherLaby     = "laby"
)

// Werte von ClientWahl.Pruefung.
const (
	// ClientPruefungKeine: nichts (oder nur ein Launcher) gewählt.
	ClientPruefungKeine = ""
	// ClientPruefungOffen: noch nicht geprüft (Erkennung läuft oder ist
	// noch nicht gelaufen).
	ClientPruefungOffen = "ungeprueft"
	// ClientPruefungOK: Launcher und Profil gibt es, das Profil ist kompatibel.
	ClientPruefungOK = "ok"
	// ClientPruefungFehlt: Launcher oder Profil gibt es nicht mehr.
	ClientPruefungFehlt = "fehlt"
	// ClientPruefungInkompatibel: das Profil gibt es, ist aber nicht mehr
	// kompatibel.
	ClientPruefungInkompatibel = "inkompatibel"
)

// ClientWahl ist die gespeicherte Wahl dieses PCs und das Ergebnis der
// letzten Prüfung.
type ClientWahl struct {
	Launcher string // LauncherStandard …; leer: nichts gewählt
	ProfilID string // leer: noch kein Profil gewählt
	// ProfilName und ModsOrdner sind der zuletzt bekannte Name und
	// Mods-Ordner des Profils (für Meldungen, wenn es nicht mehr da ist).
	ProfilName string
	ModsOrdner string
	// Pruefung: ClientPruefung…; Hinweis ist dazu der Text für den Nutzer
	// (leer bei Keine und OK).
	Pruefung string
	Hinweis  string
}

// ClientProfil ist ein Profil bzw. eine Instanz eines Launchers.
type ClientProfil struct {
	ID         string
	Name       string
	MCVersion  string // leer: unbekannt
	Loader     string // "fabric", "vanilla", … ; leer: unbekannt
	ModsOrdner string // leer: nicht bestimmbar
	Geteilt    bool   // nutzt den gemeinsamen Spielordner
	Kompatibel bool
	Grund      string // warum nicht kompatibel
	Hinweis    string // Unsicheres zu diesem Profil
}

// ClientLauncher ist das Ergebnis der Erkennung für einen Launcher.
type ClientLauncher struct {
	Launcher string
	Gefunden bool
	Profile  []ClientProfil
	Hinweis  string // Auffälliges zum Launcher als Ganzem
	// FabricFehlt (nur Standard-Launcher): Für die Zielversion ist kein
	// Fabric-Loader eingerichtet; die Instanz kann ihn installieren.
	FabricFehlt bool
}

// ClientErkennung ist die Antwort auf GET /v1/clientprofile.
type ClientErkennung struct {
	// Zielversion ist die Minecraft-Version der Wanderwelt-Mods.
	Zielversion string
	Launcher    []ClientLauncher
	Stand       time.Time
}

// FabricErgebnis ist die Antwort auf POST /v1/fabricinstall.
type FabricErgebnis struct {
	ID      string // Version im Launcher (fabric-loader-<loader>-<mc>)
	Neu     bool   // jetzt geschrieben; sonst lag sie schon da
	Hinweis string // Text für den Nutzer (leer: nichts Besonderes)
}

// ClientProfile holt die Erkennung (neu: jetzt neu lesen statt des kurz
// gemerkten Stands).
func (c *Client) ClientProfile(ctx context.Context, neu bool) (*ClientErkennung, error) {
	path := "/v1/clientprofile"
	if neu {
		path += "?neu=1"
	}
	var e ClientErkennung
	if err := c.getJSON(ctx, path, &e); err != nil {
		return nil, err
	}
	return &e, nil
}
