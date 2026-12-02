package fensterapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// Client-Mods (Reiter „Client-Mods“): Katalog mit Haken, Zustand je Mod im
// Mods-Ordner des gewählten Profils, Rückfrage (Plan) und Ausführung. Die
// Instanz rechnet, das Fenster stellt nur dar und fragt.
//
//	GET  /v1/clientmods[?neu=1] → ClientMods (JSON): wertet den Mods-Ordner
//	                              aus (nicht im Zustand: das Lesen großer
//	                              Ordner dauert); neu=1 liest Katalog, Ordner und
//	                              Grafikkarte neu. Aufrufen beim Öffnen des
//	                              Reiters und nach einem Profilwechsel, nicht
//	                              im Takt des Zustands.
//	POST /v1/clientmods/plan    = ClientModsAuswahl → ClientModsPlan: was
//	                              passieren würde (keine Nebenwirkung); das
//	                              Fenster zeigt Frage und Dateien und fragt nach.
//	POST /v1/clientmods/anwenden = {"plan": "<PlanID>"} → ClientModAktion
//	                              (202): führt genau diesen Plan einmal aus, im
//	                              Hintergrund; Fortschritt und Ergebnis stehen in
//	                              Zustand.ClientMods.Aktion. Nimmt weder Pfade
//	                              noch Adressen entgegen.
//
// Zustand.ClientMods trägt nur das zuletzt Ausgewertete und die laufende
// Aktion; es liest nie Dateien.

// Aktionsnamen (Pfad unter /v1/).
const (
	AktionClientModsPlan     = "clientmods/plan"
	AktionClientModsAnwenden = "clientmods/anwenden"
)

// Status eines Katalogeintrags (ClientModEintrag.Status).
const (
	ClientModNichtInstalliert = "nicht_installiert"
	ClientModEigen            = "eigen" // von Wanderwelt installiert (An: an oder aus)
	ClientModUpdate           = "update"
	ClientModMitgenutzt       = "mitgenutzt"
	ClientModAndereVersion    = "andere_version"
	ClientModNichtVerfuegbar  = "nicht_verfuegbar"
)

// Arten einer Aktion im Plan und im Ergebnis (ClientModPlanAktion.Art).
const (
	ClientModInstallieren  = "installieren"
	ClientModAktualisieren = "aktualisieren"
	ClientModAusschalten   = "ausschalten"
	ClientModEinschalten   = "einschalten"
	ClientModEntfernen     = "entfernen"
	ClientModMitnutzen     = "mitnutzen" // nur in der Liste vermerkt, die Datei bleibt
	ClientModVergessen     = "vergessen" // nicht mehr verwaltet, die Datei bleibt
)

// Kategorien (ClientModEintrag.Kategorie), in der Reihenfolge der Anzeige.
const (
	ClientModKern       = "kern"
	ClientModRender     = "render"
	ClientModShader     = "shader"
	ClientModWanderwelt = "wanderwelt"
)

// ClientMods ist der Zustand der Client-Mods für das Fenster.
type ClientMods struct {
	// Verfuegbar: Launcher und Profil sind gewählt, das Profil ist
	// kompatibel und hat einen Mods-Ordner. Sonst steht in Hinweis, was fehlt
	// („Wähle zuerst ein Profil …“); der Katalog ist dann nur zum Lesen da.
	Verfuegbar bool
	Hinweis    string
	// Gelesen: Die Instanz hat den Ordner ausgewertet (GET /v1/clientmods);
	// vorher sind die Einträge ohne Status. Veraltet: Die Auswertung gehört
	// zu einem anderen Profil als dem jetzt gewählten (neu lesen).
	Gelesen  bool
	Veraltet bool
	Ordner   string // der Mods-Ordner (zur Anzeige)
	// OrdnerFehlt: Der Ordner gibt es noch nicht; er wird beim ersten
	// Installieren angelegt (der Elternordner muss da sein).
	OrdnerFehlt bool
	Launcher    string // LauncherStandard …
	ProfilName  string
	Zielversion string
	// Katalog: "koordinator" (Abschnitt client_mods des Manifests) oder
	// "eingebaut" (Rückfall); KatalogHinweis erklärt, warum eingebaut.
	Katalog        string
	KatalogHinweis string
	GPU            ClientGPU
	Eintraege      []ClientModEintrag
	// ListeKaputt: .wanderwelt-mods.json war unlesbar; Wanderwelt hat sie
	// ignoriert und legt beim nächsten Schreiben eine Sicherung an. Die
	// bisherigen Dateien gelten als nicht von Wanderwelt (bei gleichem Inhalt
	// „mitgenutzt“) und werden nicht angefasst.
	ListeKaputt bool
	// Hinweise: Auffälligkeiten (viele Dateien, Ergebnis nachgeholter
	// Änderungen …).
	Hinweise []string
	// Ausstehend: Änderungen an gesperrten Dateien (Minecraft läuft), die
	// beim nächsten Start bzw. beim nächsten Einlesen angewendet werden.
	Ausstehend []ClientModAusstehend
	// Aktion: die laufende oder zuletzt beendete Änderung.
	Aktion ClientModAktion
	// Fehler: die letzten Fehlertexte (neueste zuletzt, höchstens 5).
	Fehler []string
	Stand  time.Time
}

// ClientGPU ist das Ergebnis der Grafikkarten-Erkennung. Sie ist nur ein
// Vorschlag (Notebooks mit Intel und NVIDIA): Nvidium bleibt abschaltbar.
type ClientGPU struct {
	// Unbekannt: die Abfrage hat nichts ergeben; Einträge mit der Bedingung
	// nvidia sind dann wählbar, aber nicht vorgewählt.
	Unbekannt bool
	NVIDIA    bool // Karte mit Mesh-Shadern (GTX 16xx, RTX 20xx und neuer)
	Karten    []string
	Hinweis   string
}

// ClientModEintrag ist ein Katalogeintrag mit Zustand und Haken.
type ClientModEintrag struct {
	ID           string
	Name         string
	Beschreibung string
	Kategorie    string
	Version      string // Version laut Katalog
	Groesse      int64  // Bytes (Download)
	AbhaengigVon []string
	Hinweis      string // Hinweis des Katalogs (etwa zu Nvidium und Shadern)
	// Bedingung: "" oder "nvidia"; BedingungErfuellt: ob der Eintrag
	// wählbar ist; BedingungText erklärt, wenn nicht.
	Bedingung         string
	BedingungErfuellt bool
	BedingungText     string
	// Voreinstellung: der Katalog schlägt „an“ vor. Haken: der gespeicherte
	// Wunsch dieses PCs (ohne Wunsch: Voreinstellung bei erfüllter Bedingung,
	// bei unbekannter Grafikkarte aus).
	Voreinstellung bool
	Haken          bool
	// NotwendigFuer: Namen der Mods mit Haken, die diese Mod brauchen
	// (Abhängigkeit); sie wird dann auch ohne eigenen Haken mit installiert.
	NotwendigFuer []string
	// Status: ClientMod…; StatusText ist der Satz für den Nutzer („Installiert
	// (an), Version 0.9.2“, „Bereits vorhanden (mitgenutzt)“, „Andere Version
	// vorhanden (v0.5.0)“ …).
	Status             string
	StatusText         string
	An                 bool   // eigene oder mitgenutzte Datei ist aktiv
	InstalliertVersion string // installierte Version (leer: nichts)
	Datei              string // Dateiname im Ordner
	Update             bool   // Status Update
	Warnung            string
	// Ausstehend: gemerkte Änderung (ausschalten/einschalten/entfernen) an
	// einer gesperrten Datei.
	Ausstehend string
	// Wählbar: der Haken lässt sich setzen (Bedingung erfüllt, verfügbar).
	Waehlbar bool
}

// ClientModAusstehend ist eine gemerkte Änderung.
type ClientModAusstehend struct {
	ID   string
	Name string
	Art  string // ausschalten | einschalten | entfernen
	Text string
}

// ClientModsAuswahl ist die Anfrage von POST /v1/clientmods/plan: Gewaehlt
// sind die Katalog-IDs mit Haken (die Abhängigkeiten kommen von selbst
// dazu), Entfernen die Katalog-IDs, deren eigene Datei gelöscht werden soll
// (statt sie nur auszuschalten).
type ClientModsAuswahl struct {
	Gewaehlt  []string `json:"gewaehlt"`
	Entfernen []string `json:"entfernen,omitempty"`
}

// ClientModsPlan ist die Antwort auf POST /v1/clientmods/plan: Grundlage der
// Rückfrage. Das Fenster zeigt Frage und Aktionen und schickt bei „Ja“ PlanID
// an /v1/clientmods/anwenden.
type ClientModsPlan struct {
	PlanID string
	Ordner string
	// OrdnerAnlegen: Der Mods-Ordner fehlt und wird (eine Ebene) angelegt.
	OrdnerAnlegen bool
	// Leer: Es gibt nichts zu tun (Konflikte und Warnungen können trotzdem
	// da sein).
	Leer      bool
	Aktionen  []ClientModPlanAktion
	Konflikte []ClientModKonflikt
	Warnungen []string
	// Datenmenge: Summe der Downloads in Bytes.
	Datenmenge int64
	// Frage: fertiger Text der Rückfrage (Zeilen, mit allen Dateinamen), wer
	// ihn nicht selbst bauen will.
	Frage string
}

// ClientModPlanAktion ist ein Schritt des Plans.
type ClientModPlanAktion struct {
	Art     string // ClientModInstallieren …
	ID      string
	Name    string
	Version string
	// Von: die betroffene Datei im Ordner; Datei: die Datei, die entsteht
	// bzw. der neue Name.
	Von       string
	Datei     string
	Umbenannt bool // der Name wurde wegen eines Namenskonflikts mit _wanderwelt versehen
	Groesse   int64
	Grund     string // etwa „wird von Sodium benötigt“
	Text      string // ein Satz für die Liste
}

// ClientModKonflikt ist etwas, das Wanderwelt nicht tut, und warum.
type ClientModKonflikt struct {
	ID   string
	Name string
	// Art: "andere_version", "bedingung", "nicht_verfuegbar", "abhaengigkeit",
	// "vom_nutzer_ausgeschaltet".
	Art  string
	Text string
}

// ClientModAktion ist die laufende oder zuletzt beendete Änderung.
type ClientModAktion struct {
	// Laeuft: eine Änderung läuft (nur eine zugleich). Fertig: die letzte
	// Änderung ist zu Ende, Ergebnisse und Fehler stehen darin (bleibt bis zur
	// nächsten Änderung stehen).
	Laeuft             bool
	Fertig             bool
	Schritt            int // 1-basiert
	Schritte           int
	Text               string // „Lade Sodium 0.9.2 …“
	Bytes              int64  // bisher geladen
	Gesamt             int64  // erwartet, -1 unbekannt
	Gestartet, Beendet time.Time
	Ergebnisse         []ClientModErgebnis
	// Fehler: Fehler der ganzen Änderung (abgebrochen, Ordner nicht
	// benutzbar, Rückfrage nicht mehr gültig).
	Fehler string
}

// ClientModErgebnis ist das Ergebnis eines Schritts.
type ClientModErgebnis struct {
	ID    string
	Name  string
	Art   string
	Datei string
	Ok    bool
	// Gesperrt: Die Datei war gesperrt (Minecraft läuft). Ausschalten,
	// Einschalten und Entfernen sind gemerkt (Zustand.ClientMods.Ausstehend);
	// ein Update bleibt offen.
	Gesperrt      bool
	Uebersprungen bool
	Text          string
}

// ClientMods holt die Auswertung des Mods-Ordners (GET /v1/clientmods);
// neu: Katalog, Ordner und Grafikkarte neu lesen.
func (c *Client) ClientMods(ctx context.Context, neu bool) (*ClientMods, error) {
	path := "/v1/clientmods"
	if neu {
		path += "?neu=1"
	}
	var m ClientMods
	if err := c.getJSON(ctx, path, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// ClientModsPlan erstellt den Plan zur Auswahl (POST /v1/clientmods/plan).
func (c *Client) ClientModsPlan(ctx context.Context, ausw ClientModsAuswahl) (*ClientModsPlan, error) {
	var p ClientModsPlan
	if err := c.postJSON(ctx, "/v1/clientmods/plan", ausw, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// ClientModsAnwenden führt den Plan planID aus (POST /v1/clientmods/anwenden).
func (c *Client) ClientModsAnwenden(ctx context.Context, planID string) (*ClientModAktion, error) {
	var a ClientModAktion
	if err := c.postJSON(ctx, "/v1/clientmods/anwenden", struct {
		Plan string `json:"plan"`
	}{planID}, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// postJSON schickt body als JSON an path und liest die JSON-Antwort nach out.
func (c *Client) postJSON(ctx context.Context, path string, body, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	resp, err := c.do(ctx, http.MethodPost, path, data)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return c.transportError(ctx, err)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return err
	}
	return nil
}
