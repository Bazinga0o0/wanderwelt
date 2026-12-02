package app

// Client-Mods (Reiter „Client-Mods“): Katalog, Zustand je Mod im Mods-Ordner
// des gewählten Profils, Rückfrage (Plan) und Ausführung. Die Arbeit am Ordner
// macht das Paket modlib; hier hängen Wahl (clientwahl.go), Katalog (Manifest
// des Koordinators oder eingebauter Rückfall), Grafikkarten-Erkennung, Haken je
// PC (einstellungen.json › client_mods_gewaehlt) und die Endpunkte des Fensters
// (fensterapi/clientmods.go) zusammen.
//
// Grundsätze:
//   - Das Fenster schickt nie Pfade oder Adressen, nur Katalog-IDs und die
//     Plan-ID. Den Mods-Ordner nimmt die Instanz aus der Erkennung des
//     gewählten, kompatiblen Profils.
//   - Geändert wird nur nach Rückfrage: POST …/plan erzeugt einen Plan ohne
//     Nebenwirkung, POST …/anwenden führt genau diesen Plan einmal aus (die
//     Instanz rechnet ihn vor dem Ausführen neu und lehnt bei Abweichung ab).
//   - Der Zustand (GET /v1/zustand) liest keine Dateien: Der Ordner wird nur
//     bei GET /v1/clientmods ausgewertet (Reiter öffnen, Profilwechsel).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/client"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/launcherprofile"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/modlib"
)

const (
	// clientModsKatalogFrisch: So lange gilt der geholte Katalog ohne „neu“.
	clientModsKatalogFrisch = 5 * time.Minute
	// clientModsAnsichtFrisch: So lange gilt die Auswertung des Ordners ohne
	// „neu“.
	clientModsAnsichtFrisch = 30 * time.Second
	// clientModsGPUFrisch: So lange gilt die Grafikkarten-Erkennung (kurz,
	// wenn sie nichts ergab).
	clientModsGPUFrisch      = 10 * time.Minute
	clientModsGPUUnbekannt   = time.Minute
	clientModsManifestFrist  = 10 * time.Second
	clientModsLeseFrist      = 25 * time.Second
	clientModsPlanGueltig    = 15 * time.Minute
	clientModsMaxPlaene      = 8
	clientModsMaxFehler      = 5
	clientModsMaxAuswahl     = api.MaxClientMods
	katalogQuelleKoordinator = "koordinator"
	katalogQuelleEingebaut   = "eingebaut"
)

// Austauschbar im Test (nie echte Grafikabfrage, nie echtes Netz).
var (
	clientModsGPUFn   = modlib.StandardGPUAbfrage
	clientModsHolerFn = func(a *App) modlib.Holer { return modlib.StandardHoler(koordArtefakte{a}, nil) }
)

// koordArtefakte liefert wanderwelt:-Artefakte über den angemeldeten Client.
type koordArtefakte struct{ a *App }

func (k koordArtefakte) Artifact(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	c := k.a.client()
	if c == nil {
		return nil, 0, modlib.Dauerhaft(errors.New("kein Koordinator verbunden"))
	}
	body, size, err := c.Artifact(ctx, name)
	if err != nil {
		// 4xx (Datei fehlt, kein Zugriff): ein neuer Versuch hilft nicht; 401
		// (Anmeldung läuft ab) und 408/429/5xx schon.
		if se, ok := errors.AsType[*client.StatusError](err); ok && se.StatusCode >= 400 && se.StatusCode < 500 &&
			se.StatusCode != 401 && se.StatusCode != 408 && se.StatusCode != 429 {
			return nil, 0, modlib.Dauerhaft(err)
		}
		return nil, 0, err
	}
	return body, size, nil
}

// clientModsState ist der Zustand der Client-Mods im Prozess (App.cm).
type clientModsState struct {
	mu sync.Mutex
	v  *modlib.Verwalter

	katalog        []api.ClientMod
	katalogQuelle  string
	katalogHinweis string
	katalogZeit    time.Time

	gpu     *modlib.GPU
	gpuZeit time.Time

	ansicht       *fensterapi.ClientMods // die letzte Auswertung (Kopie bei Abgabe)
	ansichtOrdner string
	ansichtZeit   time.Time

	plaene map[string]*clientModsPlan
	aktion fensterapi.ClientModAktion
	laeuft bool
	fehler []string

	lesen sync.Mutex // eine Auswertung zugleich
}

// clientModsPlan ist ein erzeugter, noch nicht angewendeter Plan.
type clientModsPlan struct {
	id       string
	ordner   string
	ziel     string
	katalog  []api.ClientMod
	bed      modlib.Bedingungen
	ausw     modlib.Auswahl
	gewaehlt []string
	sig      string
	zeit     time.Time
}

func (a *App) clientModsVerwalter() *modlib.Verwalter {
	a.cm.mu.Lock()
	defer a.cm.mu.Unlock()
	if a.cm.v == nil {
		a.cm.v = modlib.NeuerVerwalter(clientModsHolerFn(a))
	}
	return a.cm.v
}

// ---- Haken je PC (einstellungen.json) ----

// clientModsGemerkt liest den gespeicherten Wunsch: die Katalog-IDs mit
// Haken. gesetzt false: noch nie gewählt (dann gelten die Voreinstellungen).
func clientModsGemerkt() (ids []string, gesetzt bool) {
	pcMu.Lock()
	defer pcMu.Unlock()
	e, err := ladePC()
	if err != nil || e.ClientModsGewaehlt == nil {
		return nil, false
	}
	return slices.Clone(*e.ClientModsGewaehlt), true
}

// setClientModsGemerkt speichert den Wunsch; eine verdorbene Datei wird dabei
// ersetzt.
func setClientModsGemerkt(ids []string) error {
	pcMu.Lock()
	defer pcMu.Unlock()
	e, err := ladePC()
	if err != nil {
		e = pcEinstellung{}
	}
	if ids == nil {
		ids = []string{}
	}
	e.ClientModsGewaehlt = &ids
	return speicherePC(e)
}

// ---- Wahl, Katalog, Grafikkarte ----

// clientModsOrdner liefert den Mods-Ordner des gewählten, kompatiblen Profils
// (aus der Erkennung, nie aus einer Anfrage). Sonst ist hinweis der Text, was
// fehlt. frisch false: keine neue Erkennung der Launcher (nur das Gemerkte).
func (a *App) clientModsOrdner(frisch bool) (ordner string, w clientGewaehlt, hinweis string) {
	w = clientGemerkt()
	if w.Launcher == "" || w.Profil == "" {
		return "", w, "Wähle zuerst einen Launcher und ein Profil (Einstellungen › Client)."
	}
	var r fensterapi.ClientWahl
	if frisch {
		e := a.clientErkennen(false)
		r = bewerteClientWahl(w, &e)
	} else {
		r = a.clientWahlZustand()
	}
	switch r.Pruefung {
	case fensterapi.ClientPruefungOK:
	case fensterapi.ClientPruefungOffen:
		return "", w, "Das Profil wird noch geprüft …"
	default:
		return "", w, cmpOr(r.Hinweis, "Das gewählte Profil ist nicht benutzbar. Wähle ein anderes.")
	}
	if r.ModsOrdner == "" || !filepath.IsAbs(r.ModsOrdner) {
		return "", w, "Für dieses Profil lässt sich der Mods-Ordner nicht bestimmen."
	}
	return filepath.Clean(r.ModsOrdner), w, ""
}

// clientModsZiel ist die Minecraft-Version der Mods.
func (a *App) clientModsZiel() string {
	if e := a.clientGemerkteErkennung(); e != nil && e.Zielversion != "" {
		return e.Zielversion
	}
	if z := clientOptsFn().Zielversion; z != "" {
		return z
	}
	return launcherprofile.StandardZielversion
}

// clientModsKatalog liefert den Katalog: den des Koordinators (Abschnitt
// client_mods des Manifests, jeder Eintrag streng geprüft), sonst den
// eingebauten Rückfall. neu: nicht aus dem Gemerkten.
func (a *App) clientModsKatalog(ctx context.Context, neu bool) (list []api.ClientMod, quelle, hinweis string) {
	a.cm.mu.Lock()
	if !neu && a.cm.katalog != nil && time.Since(a.cm.katalogZeit) < clientModsKatalogFrisch {
		list, quelle, hinweis = slices.Clone(a.cm.katalog), a.cm.katalogQuelle, a.cm.katalogHinweis
		a.cm.mu.Unlock()
		return list, quelle, hinweis
	}
	a.cm.mu.Unlock()

	list, quelle, hinweis = a.katalogHolen(ctx)
	a.cm.mu.Lock()
	a.cm.katalog, a.cm.katalogQuelle, a.cm.katalogHinweis, a.cm.katalogZeit = slices.Clone(list), quelle, hinweis, time.Now()
	a.cm.mu.Unlock()
	return list, quelle, hinweis
}

func (a *App) katalogHolen(ctx context.Context) (list []api.ClientMod, quelle, hinweis string) {
	rueckfall := func(grund string) ([]api.ClientMod, string, string) {
		l, err := modlib.Rueckfall()
		if err != nil { // Fehler im eigenen Programm: nichts anbieten
			log.Printf("Client-Mods: %v", err)
			return nil, katalogQuelleEingebaut, "Der eingebaute Katalog ist unbrauchbar: " + err.Error()
		}
		return l, katalogQuelleEingebaut, grund
	}
	c := a.client()
	if c == nil {
		return rueckfall("Kein Koordinator verbunden: eingebauter Katalog.")
	}
	ctx, cancel := context.WithTimeout(ctx, clientModsManifestFrist)
	defer cancel()
	roh, err := c.ManifestClientMods(ctx)
	if err != nil {
		log.Printf("Client-Mods: Manifest: %v", err)
		return rueckfall("Der Koordinator ist nicht erreichbar: eingebauter Katalog.")
	}
	if len(roh) == 0 {
		return rueckfall("Der Koordinator nennt noch keine Client-Mods: eingebauter Katalog.")
	}
	list, probleme := modlib.DekodiereKatalog(roh, true)
	for _, p := range probleme {
		log.Printf("Client-Mods: Katalog des Koordinators: %s", p)
	}
	if len(list) == 0 {
		return rueckfall("Der Katalog des Koordinators ist unbrauchbar: eingebauter Katalog.")
	}
	if len(probleme) > 0 {
		hinweis = fmt.Sprintf("%d Eintrag/Einträge des Katalogs sind ungültig und fehlen (Details im Log).", len(probleme))
	}
	return list, katalogQuelleKoordinator, hinweis
}

// clientModsGPU liefert die Grafikkarten-Erkennung (gemerkt).
func (a *App) clientModsGPU(ctx context.Context, neu bool) modlib.GPU {
	a.cm.mu.Lock()
	if g := a.cm.gpu; g != nil && !neu {
		frist := clientModsGPUFrisch
		if g.Unbekannt {
			frist = clientModsGPUUnbekannt
		}
		if time.Since(a.cm.gpuZeit) < frist {
			a.cm.mu.Unlock()
			return *g
		}
	}
	a.cm.mu.Unlock()
	g := modlib.ErkenneGPU(ctx, clientModsGPUFn)
	if g.Unbekannt {
		log.Printf("Client-Mods: Grafikkarte nicht erkannt: %s", g.Fehler)
	} else {
		log.Printf("Client-Mods: Grafikkarten: %s (NVIDIA mit Mesh-Shadern: %v)", strings.Join(g.Karten, "; "), g.NVIDIA)
	}
	a.cm.mu.Lock()
	a.cm.gpu, a.cm.gpuZeit = &g, time.Now()
	a.cm.mu.Unlock()
	return g
}

func gpuAnsicht(g modlib.GPU) fensterapi.ClientGPU {
	out := fensterapi.ClientGPU{Unbekannt: g.Unbekannt, NVIDIA: g.NVIDIA, Karten: g.Karten}
	switch {
	case g.Unbekannt:
		out.Hinweis = "Die Grafikkarte ließ sich nicht erkennen. Nvidium kannst du selbst wählen, wenn du eine NVIDIA-Karte ab GTX 16xx/RTX 20xx hast."
	case g.NVIDIA:
		out.Hinweis = "NVIDIA-Karte mit Mesh-Shadern erkannt. Auf Notebooks mit Intel- und NVIDIA-Karte läuft Minecraft oft auf der Intel-Karte: Nvidium bleibt abschaltbar."
	default:
		out.Hinweis = "Keine NVIDIA-Karte mit Mesh-Shadern erkannt: Nvidium ist nicht wählbar."
	}
	return out
}

// ---- Auswertung (GET /v1/clientmods) ----

// clientModsInvalidieren verwirft die Auswertung (Profilwechsel).
func (a *App) clientModsInvalidieren() {
	a.cm.mu.Lock()
	a.cm.ansicht, a.cm.ansichtOrdner = nil, ""
	a.cm.plaene = nil
	a.cm.mu.Unlock()
}

// clientModsAktion ist die laufende Aktion (Kopie).
func (a *App) clientModsAktionKopie() fensterapi.ClientModAktion {
	a.cm.mu.Lock()
	defer a.cm.mu.Unlock()
	ak := a.cm.aktion
	ak.Ergebnisse = slices.Clone(ak.Ergebnisse)
	return ak
}

// clientModsZustand ist der Teil des Fenster-Zustands: das zuletzt
// Ausgewertete (nur, wenn es zum jetzt gewählten Profil gehört) und die
// laufende Aktion; liest keine Dateien.
func (a *App) clientModsZustand() fensterapi.ClientMods {
	ordner, _, hinweis := a.clientModsOrdner(false)
	a.cm.mu.Lock()
	defer a.cm.mu.Unlock()
	var out fensterapi.ClientMods
	if a.cm.ansicht != nil {
		out = *a.cm.ansicht
		out.Eintraege = slices.Clone(out.Eintraege)
		if a.cm.ansichtOrdner != ordner {
			out.Veraltet = true
		}
	}
	out.Verfuegbar, out.Hinweis = ordner != "", hinweis
	out.Aktion = a.cm.aktion
	out.Aktion.Ergebnisse = slices.Clone(out.Aktion.Ergebnisse)
	out.Fehler = slices.Clone(a.cm.fehler)
	return out
}

// clientModsAnsicht beantwortet GET /v1/clientmods[?neu=1].
func (a *App) clientModsAnsicht(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), clientModsLeseFrist)
	defer cancel()
	antwortJSON(w, http.StatusOK, a.clientModsAuswerten(ctx, r.URL.Query().Get("neu") == "1"))
}

// clientModsAuswerten wertet Katalog, Grafikkarte und Mods-Ordner aus und
// merkt das Ergebnis. Läuft gerade eine Änderung, gilt das Gemerkte (der
// Ordner ist im Umbau).
func (a *App) clientModsAuswerten(ctx context.Context, neu bool) (out fensterapi.ClientMods) {
	a.cm.lesen.Lock()
	defer a.cm.lesen.Unlock()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Client-Mods: Auswertung abgestürzt: %v", r)
			out = fensterapi.ClientMods{Hinweis: "Die Auswertung ist fehlgeschlagen.", Aktion: a.clientModsAktionKopie()}
		}
	}()

	ordner, w, hinweis := a.clientModsOrdner(true)
	a.cm.mu.Lock()
	laeuft := a.cm.laeuft
	if neu && !laeuft {
		a.cm.ansicht = nil
	}
	if c := a.cm.ansicht; c != nil && c.Gelesen && a.cm.ansichtOrdner == ordner && (laeuft || (!neu && time.Since(a.cm.ansichtZeit) < clientModsAnsichtFrisch)) {
		out = *c
		out.Eintraege = slices.Clone(c.Eintraege)
		a.cm.mu.Unlock()
		out.Verfuegbar, out.Hinweis = true, ""
		out.Aktion, out.Fehler = a.clientModsAktionKopie(), a.clientModsFehlerKopie()
		return out
	}
	a.cm.mu.Unlock()

	ziel := a.clientModsZiel()
	list, quelle, katHinweis := a.clientModsKatalog(ctx, neu)
	gpu := a.clientModsGPU(ctx, neu)
	out = fensterapi.ClientMods{Verfuegbar: ordner != "", Hinweis: hinweis, Launcher: w.Launcher, ProfilName: w.Name,
		Zielversion: ziel, Katalog: quelle, KatalogHinweis: katHinweis, GPU: gpuAnsicht(gpu), Stand: time.Now()}

	gewaehlt, gesetzt := clientModsGemerkt()
	bed := gpu.Bedingungen()
	var z *modlib.Zustand
	if ordner != "" {
		v := a.clientModsVerwalter()
		for _, e := range v.AusstehendeAnwenden(ordner) {
			if e.Ok {
				out.Hinweise = append(out.Hinweise, fmt.Sprintf("Nachgeholt: %s (%s).", e.Aktion.ID, e.Aktion.Art))
				log.Printf("Client-Mods: nachgeholt: %s %s", e.Aktion.Art, e.Aktion.ID)
			}
		}
		var err error
		z, err = v.Lesen(ctx, ordner, ziel, list)
		if err != nil {
			log.Printf("Client-Mods: Ordner lesen: %v", err)
			out.Verfuegbar, out.Hinweis = false, "Der Mods-Ordner lässt sich nicht auswerten: "+kurzFehler(err)
			z = nil
		}
	}
	out.Eintraege = eintraegeAnsicht(list, z, bed, gewaehlt, gesetzt)
	if z != nil {
		out.Gelesen, out.Ordner, out.OrdnerFehlt, out.ListeKaputt = true, z.Ordner, z.OrdnerFehlt, z.ListeKaputt
		out.Hinweise = append(out.Hinweise, z.Hinweise...)
		if z.Verworfen > 0 {
			out.Hinweise = append(out.Hinweise, fmt.Sprintf("%d Eintrag/Einträge der Verwaltungsliste sind ungültig und werden ignoriert.", z.Verworfen))
		}
		for _, p := range z.Ausstehend {
			name := p.ID
			for _, m := range list {
				if m.ID == p.ID {
					name = m.Name
				}
			}
			out.Ausstehend = append(out.Ausstehend, fensterapi.ClientModAusstehend{ID: p.ID, Name: name, Art: p.Art,
				Text: name + ": " + p.Art + " wird beim nächsten Start angewendet (die Datei ist gesperrt)."})
		}
	} else if ordner != "" {
		out.Ordner = ordner
	}

	a.cm.mu.Lock()
	cp := out
	cp.Aktion, cp.Fehler = fensterapi.ClientModAktion{}, nil
	a.cm.ansicht, a.cm.ansichtOrdner, a.cm.ansichtZeit = &cp, ordner, time.Now()
	a.cm.mu.Unlock()
	out.Aktion, out.Fehler = a.clientModsAktionKopie(), a.clientModsFehlerKopie()
	return out
}

func (a *App) clientModsFehlerKopie() []string {
	a.cm.mu.Lock()
	defer a.cm.mu.Unlock()
	return slices.Clone(a.cm.fehler)
}

func kurzFehler(err error) string {
	s := err.Error()
	if r := []rune(s); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return s
}

// eintraegeAnsicht macht aus Katalog und Zustand die Zeilen der Anzeige.
// z nil: noch nicht gelesen (ohne Status).
func eintraegeAnsicht(list []api.ClientMod, z *modlib.Zustand, bed modlib.Bedingungen, gewaehlt []string, gesetzt bool) []fensterapi.ClientModEintrag {
	out := make([]fensterapi.ClientModEintrag, 0, len(list))
	for _, m := range list {
		e := fensterapi.ClientModEintrag{ID: m.ID, Name: m.Name, Beschreibung: m.Beschreibung, Kategorie: m.Kategorie, Version: m.Version,
			Groesse: m.Size, AbhaengigVon: slices.Clone(m.AbhaengigVon), Hinweis: m.Hinweis, Bedingung: m.Bedingung,
			BedingungErfuellt: bed.Erfuellt(m.Bedingung), Voreinstellung: m.Voreinstellung == api.VoreinstellungAn,
			Status: fensterapi.ClientModNichtInstalliert}
		if m.Bedingung == api.BedingungNvidia {
			switch {
			case bed.Unbekannt:
				e.BedingungText = "Die Grafikkarte wurde nicht erkannt; du entscheidest, ob du eine NVIDIA-Karte ab GTX 16xx/RTX 20xx hast."
			case !bed.NVIDIA:
				e.BedingungText = "Keine NVIDIA-Karte mit Mesh-Shadern erkannt (GTX 16xx, RTX 20xx und neuer)."
			}
		}
		if z != nil {
			if s := z.Eintraege; len(s) > 0 {
				for _, ez := range s {
					if ez.ID == m.ID {
						e.Status, e.An, e.InstalliertVersion, e.Datei, e.Warnung, e.Ausstehend = ez.Status, ez.An, ez.Version, ez.Datei, ez.Warnung, ez.Ausstehend
						e.Update = ez.Status == modlib.StatusUpdate
						e.StatusText = statusText(m, ez)
					}
				}
			}
		}
		e.Waehlbar = e.BedingungErfuellt && e.Status != fensterapi.ClientModNichtVerfuegbar
		switch {
		case gesetzt:
			e.Haken = slices.Contains(gewaehlt, m.ID)
		default:
			e.Haken = e.Voreinstellung && (m.Bedingung == "" || bed.NVIDIA)
		}
		if !e.Waehlbar {
			e.Haken = false
		}
		out = append(out, e)
	}
	// Wer von einem Eintrag mit Haken gebraucht wird: wird mit installiert.
	byID := map[string]*fensterapi.ClientModEintrag{}
	for i := range out {
		byID[out[i].ID] = &out[i]
	}
	zaehle := map[string]bool{}
	var mark func(id string)
	mark = func(id string) {
		if zaehle[id] {
			return
		}
		zaehle[id] = true
		if e := byID[id]; e != nil {
			for _, d := range e.AbhaengigVon {
				if dep := byID[d]; dep != nil {
					dep.NotwendigFuer = append(dep.NotwendigFuer, e.Name)
				}
				mark(d)
			}
		}
	}
	for i := range out {
		if out[i].Haken {
			mark(out[i].ID)
		}
	}
	return out
}

func statusText(m api.ClientMod, e modlib.EintragZustand) string {
	aus := ""
	if !e.An {
		aus = " (aus)"
	}
	v := cmpOr(e.Version, "?")
	var s string
	switch e.Status {
	case modlib.StatusNichtInstalliert:
		return "Nicht installiert"
	case modlib.StatusEigen:
		if e.An {
			s = "Installiert (an), Version " + v
		} else {
			s = "Installiert (aus), Version " + v
		}
	case modlib.StatusUpdate:
		s = fmt.Sprintf("Update verfügbar: installiert %s%s, neu %s", v, aus, m.Version)
	case modlib.StatusMitgenutzt:
		s = "Bereits vorhanden (mitgenutzt), Version " + v
		if !e.An {
			s += ", von dir ausgeschaltet"
		}
	case modlib.StatusAndereVersion:
		return e.Grund
	case modlib.StatusNichtVerfuegbar:
		return e.Grund
	}
	if e.Ausstehend != "" {
		s += " – " + e.Ausstehend + " wird beim nächsten Start angewendet (Datei gesperrt)"
	}
	return s
}

// ---- Plan (POST /v1/clientmods/plan) ----

// clientModsAktionVerteilen führt clientmods/plan und clientmods/anwenden aus
// (fenster_api.go verteilt sie hierher).
func (a *App) clientModsAktionVerteilen(w http.ResponseWriter, r *http.Request, name string, body []byte) {
	switch name {
	case fensterapi.AktionClientModsPlan:
		a.clientModsPlanErzeugen(w, r, body)
	case fensterapi.AktionClientModsAnwenden:
		a.clientModsAnwenden(w, body)
	}
}

// pruefeIDs: nur wohlgeformte Katalog-IDs, höchstens clientModsMaxAuswahl,
// ohne Doppelte.
func pruefeIDs(ids []string) ([]string, bool) {
	if len(ids) > clientModsMaxAuswahl {
		return nil, false
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !api.ValidClientModID(id) {
			return nil, false
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, true
}

func (a *App) clientModsPlanErzeugen(w http.ResponseWriter, r *http.Request, body []byte) {
	var req fensterapi.ClientModsAuswahl
	if err := leseStreng(body, &req); err != nil {
		antwortFehler(w, http.StatusBadRequest, "Welche Mods? Erwartet {\"gewaehlt\": […], \"entfernen\": […]} mit Katalog-IDs.")
		return
	}
	gewaehlt, ok1 := pruefeIDs(req.Gewaehlt)
	entfernen, ok2 := pruefeIDs(req.Entfernen)
	if !ok1 || !ok2 {
		antwortFehler(w, http.StatusBadRequest, "Die Auswahl enthält etwas, das keine Katalog-ID ist.")
		return
	}
	ordner, _, hinweis := a.clientModsOrdner(true)
	if ordner == "" {
		antwortFehler(w, http.StatusConflict, hinweis)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), clientModsLeseFrist)
	defer cancel()
	ziel := a.clientModsZiel()
	list, _, _ := a.clientModsKatalog(ctx, false)
	if len(list) == 0 {
		antwortFehler(w, http.StatusConflict, "Es gibt keinen Katalog der Client-Mods.")
		return
	}
	gpu := a.clientModsGPU(ctx, false)
	ausw := modlib.Auswahl{Gewaehlt: gewaehlt, Entfernen: entfernen}
	plan, err := a.clientModsVerwalter().Planen(ctx, ordner, ziel, list, gpu.Bedingungen(), ausw)
	if err != nil {
		if errors.Is(err, modlib.ErrOrdner) {
			antwortFehler(w, http.StatusConflict, kurzFehler(err))
		} else {
			antwortFehler(w, http.StatusBadRequest, kurzFehler(err))
		}
		return
	}
	var idb [16]byte
	rand.Read(idb[:])
	id := hex.EncodeToString(idb[:])
	jetzt := time.Now()
	a.cm.mu.Lock()
	if a.cm.plaene == nil {
		a.cm.plaene = map[string]*clientModsPlan{}
	}
	for k, p := range a.cm.plaene {
		if jetzt.Sub(p.zeit) > clientModsPlanGueltig {
			delete(a.cm.plaene, k)
		}
	}
	for len(a.cm.plaene) >= clientModsMaxPlaene { // den ältesten verwerfen
		var alt string
		for k, p := range a.cm.plaene {
			if alt == "" || p.zeit.Before(a.cm.plaene[alt].zeit) {
				alt = k
			}
		}
		delete(a.cm.plaene, alt)
	}
	a.cm.plaene[id] = &clientModsPlan{id: id, ordner: ordner, ziel: ziel, katalog: slices.Clone(list), bed: gpu.Bedingungen(), ausw: ausw,
		gewaehlt: gewaehlt, sig: plan.Signatur, zeit: jetzt}
	a.cm.mu.Unlock()
	antwortJSON(w, http.StatusOK, planAnsicht(id, plan, list))
}

func planAnsicht(id string, p *modlib.Plan, katalog []api.ClientMod) fensterapi.ClientModsPlan {
	out := fensterapi.ClientModsPlan{PlanID: id, Ordner: p.Ordner, OrdnerAnlegen: p.OrdnerAnlegen, Leer: p.Leer(),
		Datenmenge: p.Datenmenge, Warnungen: slices.Clone(p.Warnungen)}
	for _, a := range p.Aktionen {
		out.Aktionen = append(out.Aktionen, fensterapi.ClientModPlanAktion{Art: a.Art, ID: a.ID, Name: a.Name, Version: a.Version, Von: a.Von,
			Datei: a.Datei, Umbenannt: a.Umbenannt, Groesse: a.Groesse, Grund: a.Grund, Text: aktionText(a)})
	}
	for _, k := range p.Konflikte {
		out.Konflikte = append(out.Konflikte, fensterapi.ClientModKonflikt{ID: k.ID, Name: k.Name, Art: k.Art, Text: k.Text})
	}
	var b strings.Builder
	if p.Leer() {
		b.WriteString("Im Mods-Ordner gibt es nichts zu ändern.")
	} else {
		fmt.Fprintf(&b, "Wanderwelt ändert im Mods-Ordner %s:\n", p.Ordner)
		if p.OrdnerAnlegen {
			b.WriteString("- Der Ordner wird angelegt.\n")
		}
		for _, a := range out.Aktionen {
			b.WriteString("- " + a.Text + "\n")
		}
		if p.Datenmenge > 0 {
			fmt.Fprintf(&b, "\nDownload: %s.\n", humanSize(p.Datenmenge))
		}
		b.WriteString("\nAndere Dateien im Ordner fasst Wanderwelt nicht an.")
	}
	for _, k := range out.Konflikte {
		b.WriteString("\n- " + k.Name + ": " + k.Text)
	}
	for _, s := range out.Warnungen {
		b.WriteString("\n- Achtung: " + s)
	}
	out.Frage = b.String()
	return out
}

func aktionText(a modlib.Aktion) string {
	zusatz := ""
	if a.Grund != "" {
		zusatz = " (" + a.Grund + ")"
	}
	switch a.Art {
	case modlib.AktionInstallieren:
		s := fmt.Sprintf("%s %s installieren → %s", a.Name, a.Version, a.Datei)
		if a.Groesse > 0 {
			s += " (" + humanSize(a.Groesse) + ")"
		}
		if a.Umbenannt {
			s += " – der Dateiname ist schon belegt, deshalb mit Suffix _wanderwelt"
		}
		return s + zusatz
	case modlib.AktionAktualisieren:
		s := fmt.Sprintf("%s auf %s aktualisieren: %s wird durch %s ersetzt", a.Name, a.Version, a.Von, a.Datei)
		if a.Umbenannt {
			s += " (Suffix _wanderwelt wegen eines belegten Dateinamens)"
		}
		return s + zusatz
	case modlib.AktionAusschalten:
		return fmt.Sprintf("%s ausschalten: %s → %s", a.Name, a.Von, a.Datei)
	case modlib.AktionEinschalten:
		return fmt.Sprintf("%s einschalten: %s → %s%s", a.Name, a.Von, a.Datei, zusatz)
	case modlib.AktionEntfernen:
		return fmt.Sprintf("%s entfernen: %s wird gelöscht", a.Name, a.Von)
	case modlib.AktionMitnutzen:
		return fmt.Sprintf("%s: bereits vorhanden (%s), wird mitgenutzt; die Datei bleibt unverändert", a.Name, a.Von)
	case modlib.AktionVergessen:
		return fmt.Sprintf("%s: wird nicht mehr verwaltet; die Datei %s bleibt, wie sie ist", a.Name, a.Von)
	}
	return a.Art + " " + a.Name
}

// ---- Anwenden (POST /v1/clientmods/anwenden) ----

func (a *App) clientModsAnwenden(w http.ResponseWriter, body []byte) {
	var req struct {
		Plan string `json:"plan"`
	}
	if err := leseStreng(body, &req); err != nil || req.Plan == "" || len(req.Plan) > 64 {
		antwortFehler(w, http.StatusBadRequest, "Welcher Plan? Erwartet {\"plan\": \"<Plan-ID>\"}.")
		return
	}
	a.cm.mu.Lock()
	if a.cm.laeuft {
		a.cm.mu.Unlock()
		antwortFehler(w, http.StatusConflict, "Es läuft schon eine Änderung der Client-Mods.")
		return
	}
	p := a.cm.plaene[req.Plan]
	delete(a.cm.plaene, req.Plan) // ein Plan gilt genau einmal
	if p == nil {
		a.cm.mu.Unlock()
		antwortFehler(w, http.StatusNotFound, "Diese Rückfrage gilt nicht (mehr). Bitte neu auswählen.")
		return
	}
	if time.Since(p.zeit) > clientModsPlanGueltig {
		a.cm.mu.Unlock()
		antwortFehler(w, http.StatusGone, "Die Rückfrage ist zu alt. Bitte neu auswählen.")
		return
	}
	a.cm.mu.Unlock()

	ordner, _, hinweis := a.clientModsOrdner(true)
	if ordner == "" || ordner != p.ordner {
		antwortFehler(w, http.StatusConflict, cmpOr(hinweis, "Das gewählte Profil hat sich seit der Rückfrage geändert. Bitte neu auswählen."))
		return
	}
	a.cm.mu.Lock()
	if a.cm.laeuft { // zwischen den Sperren gestartet
		a.cm.mu.Unlock()
		antwortFehler(w, http.StatusConflict, "Es läuft schon eine Änderung der Client-Mods.")
		return
	}
	a.cm.laeuft = true
	a.cm.aktion = fensterapi.ClientModAktion{Laeuft: true, Gesamt: -1, Gestartet: time.Now(), Text: "Wird vorbereitet …"}
	if a.cm.ansicht != nil { // die Haken gelten ab jetzt
		for i := range a.cm.ansicht.Eintraege {
			a.cm.ansicht.Eintraege[i].Haken = slices.Contains(p.gewaehlt, a.cm.ansicht.Eintraege[i].ID) && a.cm.ansicht.Eintraege[i].Waehlbar
		}
	}
	a.cm.mu.Unlock()
	if err := setClientModsGemerkt(p.gewaehlt); err != nil {
		log.Printf("Client-Mods: Auswahl nicht gespeichert: %v", err)
	}
	log.Printf("Client-Mods: Änderung gestartet (%d Mods gewählt, Fenster)", len(p.gewaehlt))
	go a.clientModsLauf(p)
	antwortJSON(w, http.StatusAccepted, a.clientModsAktionKopie())
}

// clientModsLauf führt den Plan aus (eigener Faden) und hält den Fortschritt.
func (a *App) clientModsLauf(p *clientModsPlan) {
	var res *modlib.Ergebnis
	var err error
	func() {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("Absturz bei der Änderung: %v", r)
				log.Printf("Client-Mods: %v", err)
			}
		}()
		res, err = a.clientModsVerwalter().Anwenden(a.ctx, p.ordner, p.ziel, p.katalog, p.bed, p.ausw, p.sig, func(f modlib.Fortschritt) {
			a.cm.mu.Lock()
			ak := &a.cm.aktion
			ak.Schritt, ak.Schritte, ak.Bytes, ak.Gesamt = f.Schritt, f.Schritte, f.Bytes, f.Gesamt
			ak.Text = fortschrittText(f.Aktion)
			a.cm.mu.Unlock()
		})
	}()

	namen := map[string]string{}
	for _, m := range p.katalog {
		namen[m.ID] = m.Name
	}
	var ergebnisse []fensterapi.ClientModErgebnis
	var fehler []string
	if res != nil {
		for _, ae := range res.Aktionen {
			ergebnisse = append(ergebnisse, fensterapi.ClientModErgebnis{ID: ae.Aktion.ID, Name: ae.Aktion.Name, Art: ae.Aktion.Art,
				Datei: cmpOr(ae.Aktion.Datei, ae.Aktion.Von), Ok: ae.Ok, Gesperrt: ae.Gesperrt, Uebersprungen: ae.Uebersprungen, Text: ae.Text})
			log.Printf("Client-Mods: %s %s: %s", ae.Aktion.Art, ae.Aktion.ID, ergebnisText(ae))
		}
		fehler = res.Fehler
	}
	gesamtFehler := ""
	switch {
	case errors.Is(err, modlib.ErrPlanGeaendert):
		gesamtFehler = "Der Mods-Ordner hat sich seit der Rückfrage geändert. Es wurde nichts geändert; bitte neu auswählen."
	case errors.Is(err, context.Canceled):
		gesamtFehler = "Abgebrochen."
	case err != nil:
		gesamtFehler = kurzFehler(err)
	}
	if gesamtFehler != "" {
		log.Printf("Client-Mods: Änderung nicht vollständig: %s", gesamtFehler)
	}

	// Neu einlesen (solange die Aktion noch als laufend gilt), damit der Zustand
	// beim Ende gleich den neuen Stand zeigt.
	a.cm.mu.Lock()
	a.cm.ansicht, a.cm.ansichtOrdner = nil, ""
	a.cm.mu.Unlock()
	if a.ctx.Err() == nil {
		ctx, cancel := context.WithTimeout(a.ctx, clientModsLeseFrist)
		a.clientModsAuswerten(ctx, false)
		cancel()
	}

	a.cm.mu.Lock()
	a.cm.aktion = fensterapi.ClientModAktion{Fertig: true, Gesamt: -1, Gestartet: a.cm.aktion.Gestartet, Beendet: time.Now(),
		Ergebnisse: ergebnisse, Fehler: gesamtFehler, Schritte: len(ergebnisse), Schritt: len(ergebnisse)}
	for _, f := range fehler {
		a.cm.fehler = append(a.cm.fehler, f)
	}
	if gesamtFehler != "" {
		a.cm.fehler = append(a.cm.fehler, gesamtFehler)
	}
	if n := len(a.cm.fehler); n > clientModsMaxFehler {
		a.cm.fehler = slices.Clone(a.cm.fehler[n-clientModsMaxFehler:])
	}
	a.cm.laeuft = false
	a.cm.mu.Unlock()
}

func fortschrittText(ak modlib.Aktion) string {
	switch ak.Art {
	case modlib.AktionInstallieren:
		return fmt.Sprintf("Lade %s %s …", ak.Name, ak.Version)
	case modlib.AktionAktualisieren:
		return fmt.Sprintf("Aktualisiere %s auf %s …", ak.Name, ak.Version)
	case modlib.AktionAusschalten:
		return fmt.Sprintf("Schalte %s aus …", ak.Name)
	case modlib.AktionEinschalten:
		return fmt.Sprintf("Schalte %s ein …", ak.Name)
	case modlib.AktionEntfernen:
		return fmt.Sprintf("Entferne %s …", ak.Name)
	}
	return ak.Name + " …"
}

func ergebnisText(ae modlib.AktionErgebnis) string {
	switch {
	case ae.Ok:
		return cmpOr(ae.Text, "ok")
	case ae.Gesperrt:
		return "gesperrt: " + ae.Text
	case ae.Uebersprungen:
		return ae.Text
	}
	return "Fehler: " + ae.Text
}

// clientModsStartPruefung wendet beim Start der Instanz gemerkte Änderungen
// an gesperrten Dateien an (clientStart, im Hintergrund).
func (a *App) clientModsStartPruefung(ordner string) {
	if ordner == "" {
		return
	}
	for _, e := range a.clientModsVerwalter().AusstehendeAnwenden(ordner) {
		log.Printf("Client-Mods: Start: %s %s: %s", e.Aktion.Art, e.Aktion.ID, ergebnisText(e))
	}
}

var _ = json.Marshal
