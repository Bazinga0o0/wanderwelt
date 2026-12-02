package app

// Launcher- und Profilwahl für die Client-Mods (Einstellungen › Client):
// Erkennen der Profile (Paket launcherprofile, nur lesend), Wahl je PC in
// einstellungen.json, Fabric nachinstallieren (Standard-Launcher, deps) und
// den Mods-Ordner des gewählten Profils im Explorer öffnen. Noch keine
// Mod-Installation.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/deps"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/launcherprofile"
)

// Aktionen und Ansicht des Fensters (fenster_api.go verteilt sie hierher).
const (
	aktionClientWahl    = "clientwahl"    // Launcher und Profil wählen (je PC)
	aktionFabricInstall = "fabricinstall" // Fabric im Standard-Launcher nachinstallieren
	aktionClientOrdner  = "clientordner"  // Mods-Ordner des gewählten Profils öffnen
)

const (
	// clientFrisch: So lange gilt eine Erkennung ohne „neu“.
	clientFrisch = 10 * time.Second
	// clientInstallFrist: Obergrenze der Fabric-Installation.
	clientInstallFrist = 26 * time.Second
	// maxProfilID: längere Profil-IDs gibt es nicht.
	maxProfilID = 200
)

// Austauschbar im Test (nie echte Launcher, nie echtes Netz).
var (
	erkenneClientFn = launcherprofile.Erkennen
	clientOptsFn    = func() launcherprofile.Opts { return launcherprofile.Opts{} }
	installFabricFn = deps.InstallFabric
	ensureProfilFn  = deps.EnsureLauncherProfile
)

// clientWahlCache hält die letzte Erkennung (für Zustand und Prüfung) und
// serialisiert Erkennung und Installation.
type clientWahlCache struct {
	detMu     sync.Mutex // eine Erkennung zugleich
	installMu sync.Mutex // eine Installation zugleich
	mu        sync.Mutex // schützt e
	e         *fensterapi.ClientErkennung
}

// launcherName ist der Anzeigename für Meldungen.
func launcherName(l string) string {
	switch l {
	case fensterapi.LauncherStandard:
		return "Standard-Minecraft-Launcher"
	case fensterapi.LauncherModrinth:
		return "Modrinth App"
	case fensterapi.LauncherLaby:
		return "Laby Client"
	}
	return l
}

func bekannterLauncher(l string) bool {
	return l == fensterapi.LauncherStandard || l == fensterapi.LauncherModrinth || l == fensterapi.LauncherLaby
}

// ---- Gespeicherte Wahl (je PC) ----

// clientGewaehlt ist die gespeicherte Wahl.
type clientGewaehlt struct{ Launcher, Profil, Name, Mods string }

// clientGemerkt liest die Wahl (verdorbene Datei: nichts gewählt).
func clientGemerkt() clientGewaehlt {
	pcMu.Lock()
	defer pcMu.Unlock()
	e, err := ladePC()
	if err != nil {
		return clientGewaehlt{}
	}
	return clientGewaehlt{e.ClientLauncher, e.ClientProfil, e.ClientProfilName, e.ClientModsOrdner}
}

// setClientGemerkt speichert die Wahl; eine verdorbene Datei wird dabei
// ersetzt.
func setClientGemerkt(w clientGewaehlt) error {
	pcMu.Lock()
	defer pcMu.Unlock()
	e, err := ladePC()
	if err != nil {
		e = pcEinstellung{}
	}
	e.ClientLauncher, e.ClientProfil, e.ClientProfilName, e.ClientModsOrdner = w.Launcher, w.Profil, w.Name, w.Mods
	return speicherePC(e)
}

// clientNachziehen schreibt Name und Mods-Ordner des gewählten Profils neu,
// wenn sie sich geändert haben und die Wahl noch dieselbe ist.
func clientNachziehen(von, nach clientGewaehlt) error {
	pcMu.Lock()
	defer pcMu.Unlock()
	e, err := ladePC()
	if err != nil || e.ClientLauncher != von.Launcher || e.ClientProfil != von.Profil {
		return err
	}
	if e.ClientProfilName == nach.Name && e.ClientModsOrdner == nach.Mods {
		return nil
	}
	e.ClientProfilName, e.ClientModsOrdner = nach.Name, nach.Mods
	return speicherePC(e)
}

// ---- Erkennung ----

func clientProfilVon(p launcherprofile.Profil) fensterapi.ClientProfil {
	return fensterapi.ClientProfil{ID: p.ID, Name: p.Name, MCVersion: p.MCVersion, Loader: p.Loader,
		ModsOrdner: p.ModsOrdner, Geteilt: p.Geteilt, Kompatibel: p.Kompatibel, Grund: p.Grund, Hinweis: p.Hinweis}
}

// clientErkennungVon übersetzt das Ergebnis des Pakets in den Typ der
// Schnittstelle (die Reihenfolge der Launcher bleibt).
func clientErkennungVon(ziel string, erk []launcherprofile.Erkannt, jetzt time.Time) fensterapi.ClientErkennung {
	out := fensterapi.ClientErkennung{Zielversion: ziel, Stand: jetzt}
	for _, e := range erk {
		l := fensterapi.ClientLauncher{Launcher: string(e.Launcher), Gefunden: e.Gefunden, Hinweis: e.Hinweis, FabricFehlt: e.FabricFehlt}
		for _, p := range e.Profile {
			l.Profile = append(l.Profile, clientProfilVon(p))
		}
		out.Launcher = append(out.Launcher, l)
	}
	return out
}

// erkenneSicher ruft die Erkennung auf; ein Panic wird zum Hinweis statt zum
// Absturz der Instanz.
func erkenneSicher() (e fensterapi.ClientErkennung) {
	opts := clientOptsFn()
	ziel := opts.Zielversion
	if ziel == "" {
		ziel = launcherprofile.StandardZielversion
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Client-Wahl: Erkennung abgestürzt: %v", r)
			e = fensterapi.ClientErkennung{Zielversion: ziel, Stand: time.Now()}
			for _, l := range []string{fensterapi.LauncherStandard, fensterapi.LauncherModrinth, fensterapi.LauncherLaby} {
				e.Launcher = append(e.Launcher, fensterapi.ClientLauncher{Launcher: l, Hinweis: "Die Erkennung ist fehlgeschlagen."})
			}
		}
	}()
	return clientErkennungVon(ziel, erkenneClientFn(opts), time.Now())
}

// clientErkennen liefert die Erkennung: die gemerkte, wenn sie jünger als
// clientFrisch ist und neu nicht verlangt wird, sonst eine frische (die
// Instanz liest dafür Launcher-Dateien; es läuft nur eine Erkennung
// zugleich). Danach wird die gespeicherte Wahl geprüft und nachgezogen.
func (a *App) clientErkennen(neu bool) fensterapi.ClientErkennung {
	c := &a.cw
	c.detMu.Lock()
	defer c.detMu.Unlock()
	c.mu.Lock()
	if e := c.e; !neu && e != nil && time.Since(e.Stand) < clientFrisch {
		c.mu.Unlock()
		return *e
	}
	c.mu.Unlock()

	e := erkenneSicher()
	c.mu.Lock()
	c.e = &e
	c.mu.Unlock()
	a.clientWahlNachziehen(e)
	return e
}

// clientGemerkteErkennung ist die letzte Erkennung (nil: noch keine).
func (a *App) clientGemerkteErkennung() *fensterapi.ClientErkennung {
	a.cw.mu.Lock()
	defer a.cw.mu.Unlock()
	return a.cw.e
}

// clientStart prüft beim Start der Instanz einmal, ob die gewählte Wahl noch
// gilt (im Hintergrund; Zustand und Fenster sehen das Ergebnis danach).
func (a *App) clientStart() {
	w := clientGemerkt()
	if w.Launcher == "" {
		return // nichts gewählt: nichts zu prüfen, nichts zu lesen
	}
	e := a.clientErkennen(true)
	r := bewerteClientWahl(w, &e)
	log.Printf("Client-Wahl: %s / %s: %s", launcherName(w.Launcher), cmpOr(w.Name, w.Profil), cmpOr(r.Pruefung, "ohne Profil"))
	if r.Pruefung == fensterapi.ClientPruefungOK {
		a.clientModsStartPruefung(r.ModsOrdner) // gemerkte Änderungen an gesperrten Dateien nachholen
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// clientWahlNachziehen hält Name und Mods-Ordner der gespeicherten Wahl auf
// dem Stand der Erkennung (nur bei kompatiblem Profil).
func (a *App) clientWahlNachziehen(e fensterapi.ClientErkennung) {
	w := clientGemerkt()
	if w.Profil == "" {
		return
	}
	p := profilIn(&e, w.Launcher, w.Profil)
	if p == nil || !p.Kompatibel {
		return
	}
	if err := clientNachziehen(w, clientGewaehlt{w.Launcher, w.Profil, p.Name, p.ModsOrdner}); err != nil {
		log.Printf("Client-Wahl: Nachziehen: %v", err)
	}
}

// launcherIn und profilIn suchen in einer Erkennung.
func launcherIn(e *fensterapi.ClientErkennung, launcher string) *fensterapi.ClientLauncher {
	if e == nil {
		return nil
	}
	for i := range e.Launcher {
		if e.Launcher[i].Launcher == launcher {
			return &e.Launcher[i]
		}
	}
	return nil
}

func profilIn(e *fensterapi.ClientErkennung, launcher, id string) *fensterapi.ClientProfil {
	l := launcherIn(e, launcher)
	if l == nil {
		return nil
	}
	for i := range l.Profile {
		if l.Profile[i].ID == id {
			return &l.Profile[i]
		}
	}
	return nil
}

// bewerteClientWahl macht aus der gespeicherten Wahl und der letzten
// Erkennung (nil: noch keine) den Teil des Zustands.
func bewerteClientWahl(w clientGewaehlt, e *fensterapi.ClientErkennung) fensterapi.ClientWahl {
	out := fensterapi.ClientWahl{Launcher: w.Launcher, ProfilID: w.Profil, ProfilName: w.Name, ModsOrdner: w.Mods}
	if w.Launcher == "" {
		return out
	}
	if e == nil {
		if w.Profil != "" {
			out.Pruefung = fensterapi.ClientPruefungOffen
		}
		return out
	}
	l := launcherIn(e, w.Launcher)
	if l == nil || !l.Gefunden {
		out.Pruefung = fensterapi.ClientPruefungFehlt
		out.Hinweis = launcherName(w.Launcher) + " ist auf diesem PC nicht mehr zu finden. Wähle einen anderen Launcher."
		return out
	}
	if w.Profil == "" {
		return out
	}
	name := cmpOr(w.Name, w.Profil)
	p := profilIn(e, w.Launcher, w.Profil)
	switch {
	case p == nil:
		out.Pruefung = fensterapi.ClientPruefungFehlt
		out.Hinweis = "Das gewählte Profil „" + name + "“ gibt es nicht mehr. Wähle ein anderes."
	case !p.Kompatibel:
		out.Pruefung = fensterapi.ClientPruefungInkompatibel
		out.Hinweis = "Das gewählte Profil „" + cmpOr(p.Name, name) + "“ ist nicht mehr kompatibel: " + cmpOr(p.Grund, "es passt nicht zu den Wanderwelt-Mods") + "."
	default:
		out.Pruefung = fensterapi.ClientPruefungOK
		out.ProfilName, out.ModsOrdner = p.Name, p.ModsOrdner
	}
	return out
}

// clientWahlZustand ist der Teil des Fenster-Zustands. Er liest nur die
// Datei und die letzte Erkennung (nie die Launcher).
func (a *App) clientWahlZustand() fensterapi.ClientWahl {
	return bewerteClientWahl(clientGemerkt(), a.clientGemerkteErkennung())
}

// clientProfileAnsicht beantwortet GET /v1/clientprofile[?neu=1].
func (a *App) clientProfileAnsicht(w http.ResponseWriter, r *http.Request) {
	antwortJSON(w, http.StatusOK, a.clientErkennen(r.URL.Query().Get("neu") == "1"))
}

// ---- Aktionen ----

// clientAktion führt clientwahl, fabricinstall und clientordner aus.
func (a *App) clientAktion(w http.ResponseWriter, r *http.Request, name string, body []byte) {
	switch name {
	case aktionClientWahl:
		a.clientWahlSetzen(w, body)
	case aktionFabricInstall:
		a.fabricInstallieren(w, r)
	case aktionClientOrdner:
		a.clientOrdnerOeffnen(w)
	}
}

// pruefeProfilID: nur ein einzelner, kurzer Text ohne Steuerzeichen.
func pruefeProfilID(id string) bool {
	if id == "" || len(id) > maxProfilID {
		return false
	}
	for _, r := range id {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// clientWahlSetzen: POST /v1/clientwahl {"launcher", "profil"}. Beides leer
// hebt die Wahl auf; nur der Launcher wählt ihn ohne Profil. Gewählt werden
// kann nur, was die Erkennung kennt und was kompatibel ist.
func (a *App) clientWahlSetzen(w http.ResponseWriter, body []byte) {
	var req struct {
		Launcher string `json:"launcher"`
		Profil   string `json:"profil"`
	}
	if err := leseStreng(body, &req); err != nil {
		antwortFehler(w, http.StatusBadRequest, "Welcher Launcher, welches Profil? Erwartet {\"launcher\": …, \"profil\": …}.")
		return
	}
	switch {
	case req.Launcher == "" && req.Profil == "":
		if err := setClientGemerkt(clientGewaehlt{}); err != nil {
			log.Printf("Client-Wahl: speichern: %v", err)
			antwortFehler(w, http.StatusInternalServerError, "Die Wahl lässt sich nicht speichern: "+err.Error())
			return
		}
		log.Printf("Client-Wahl: aufgehoben (Fenster)")
		a.clientModsInvalidieren()
		antwortJSON(w, http.StatusOK, a.clientWahlZustand())
		return
	case !bekannterLauncher(req.Launcher):
		antwortFehler(w, http.StatusBadRequest, "Diesen Launcher kennt wanderwelt nicht.")
		return
	case req.Profil != "" && !pruefeProfilID(req.Profil):
		antwortFehler(w, http.StatusBadRequest, "Dieses Profil gibt es nicht.")
		return
	}

	e := a.clientErkennen(false)
	l := launcherIn(&e, req.Launcher)
	if l == nil || !l.Gefunden {
		antwortFehler(w, http.StatusConflict, launcherName(req.Launcher)+" wurde auf diesem PC nicht gefunden.")
		return
	}
	neu := clientGewaehlt{Launcher: req.Launcher}
	if req.Profil != "" {
		p := profilIn(&e, req.Launcher, req.Profil)
		switch {
		case p == nil:
			antwortFehler(w, http.StatusConflict, "Dieses Profil gibt es nicht (mehr). Lies die Liste mit „Neu erkennen“ neu ein.")
			return
		case !p.Kompatibel:
			antwortFehler(w, http.StatusConflict, "Dieses Profil passt nicht zu den Wanderwelt-Mods: "+cmpOr(p.Grund, "nicht kompatibel")+".")
			return
		}
		neu.Profil, neu.Name, neu.Mods = p.ID, p.Name, p.ModsOrdner
	}
	if err := setClientGemerkt(neu); err != nil {
		log.Printf("Client-Wahl: speichern: %v", err)
		antwortFehler(w, http.StatusInternalServerError, "Die Wahl lässt sich nicht speichern: "+err.Error())
		return
	}
	log.Printf("Client-Wahl: %s, Profil %q (Fenster)", launcherName(neu.Launcher), neu.Name)
	a.clientModsInvalidieren()
	antwortJSON(w, http.StatusOK, a.clientWahlZustand())
}

// fabricInstallieren: POST /v1/fabricinstall. Legt das Fabric-Loader-Profil
// der Zielversion im .minecraft-Ordner ab und stellt das Launcher-Profil
// wanderwelt darauf um; die Rückfrage stellt das Fenster.
func (a *App) fabricInstallieren(w http.ResponseWriter, r *http.Request) {
	c := &a.cw
	if !c.installMu.TryLock() {
		antwortFehler(w, http.StatusConflict, "Fabric wird gerade schon installiert.")
		return
	}
	defer c.installMu.Unlock()

	e := a.clientErkennen(false)
	if l := launcherIn(&e, fensterapi.LauncherStandard); l == nil || !l.Gefunden {
		antwortFehler(w, http.StatusConflict, "Der Standard-Minecraft-Launcher wurde nicht gefunden. Starte ihn einmal, dann geht es hier weiter.")
		return
	}
	ziel := e.Zielversion
	ctx, cancel := context.WithTimeout(r.Context(), clientInstallFrist)
	defer cancel()
	res, err := installFabricFn(ctx, ziel)
	if err != nil {
		log.Printf("Fabric installieren (%s): %v", ziel, err)
		antwortFehler(w, http.StatusInternalServerError, err.Error())
		return
	}
	log.Printf("Fabric %s für Minecraft %s: %s (Fenster)", res.ID, ziel, map[bool]string{true: "installiert", false: "war schon da"}[res.Neu])

	out := fensterapi.FabricErgebnis{ID: res.ID, Neu: res.Neu}
	if err := ensureProfilFn(ziel); err != nil {
		log.Printf("Launcher-Profil nach Fabric-Installation: %v", err)
		if errors.Is(err, fs.ErrNotExist) {
			out.Hinweis = "Das Profil „wanderwelt“ legt wanderwelt an, sobald der Minecraft-Launcher einmal gestartet wurde."
		} else {
			out.Hinweis = "Das Launcher-Profil „wanderwelt“ ließ sich nicht auf Fabric umstellen: " + err.Error()
		}
	}
	a.clientErkennen(true)
	antwortJSON(w, http.StatusOK, out)
}

// clientOrdnerOeffnen: POST /v1/clientordner. Öffnet den Mods-Ordner des
// gewählten, kompatiblen Profils (nie einen Pfad aus der Anfrage). Fehlt der
// Ordner selbst, aber nicht sein Elternordner, legt die Instanz nur diesen
// einen leeren Ordner an.
func (a *App) clientOrdnerOeffnen(w http.ResponseWriter) {
	g := clientGemerkt()
	if g.Launcher == "" || g.Profil == "" {
		antwortFehler(w, http.StatusConflict, "Wähle zuerst ein Profil.")
		return
	}
	e := a.clientErkennen(false)
	p := profilIn(&e, g.Launcher, g.Profil)
	if p == nil || !p.Kompatibel {
		antwortFehler(w, http.StatusConflict, "Das gewählte Profil gibt es nicht mehr oder es ist nicht mehr kompatibel. Wähle ein anderes.")
		return
	}
	dir := p.ModsOrdner
	if dir == "" || !filepath.IsAbs(dir) {
		antwortFehler(w, http.StatusConflict, "Für dieses Profil lässt sich der Mods-Ordner nicht bestimmen.")
		return
	}
	dir = filepath.Clean(dir)
	fi, err := os.Stat(dir)
	switch {
	case err == nil && !fi.IsDir():
		antwortFehler(w, http.StatusConflict, dir+" ist kein Ordner.")
		return
	case errors.Is(err, fs.ErrNotExist):
		if pf, perr := os.Stat(filepath.Dir(dir)); perr != nil || !pf.IsDir() {
			antwortFehler(w, http.StatusConflict, "Der Ordner "+dir+" entsteht erst, wenn das Profil einmal gestartet wurde.")
			return
		}
		if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			antwortFehler(w, http.StatusInternalServerError, fmt.Sprintf("Der Mods-Ordner lässt sich nicht anlegen: %v", err))
			return
		}
	case err != nil:
		antwortFehler(w, http.StatusInternalServerError, "Der Mods-Ordner lässt sich nicht lesen: "+err.Error())
		return
	}
	if err := openFolder(dir); err != nil {
		antwortFehler(w, http.StatusInternalServerError, err.Error())
		return
	}
	log.Printf("Mods-Ordner geöffnet: %s", strings.TrimSpace(dir))
	antwortJSON(w, http.StatusOK, struct{}{})
}
