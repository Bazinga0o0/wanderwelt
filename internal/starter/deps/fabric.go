package deps

// Fabric-Loader für den Standard-Minecraft-Launcher nachinstallieren, ohne
// den Java-Installer von Fabric: Das Launcher-Profil (eine kleine JSON-Datei)
// kommt von meta.fabricmc.net und wird als
// versions\fabric-loader-<loader>-<mc>\fabric-loader-<loader>-<mc>.json im
// .minecraft-Ordner abgelegt. Die Bibliotheken lädt der Launcher beim ersten
// Start des Profils selbst. Geschrieben wird nur diese eine Datei, nie
// anderswo und nie über eine vorhandene Datei.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// fabricMetaURL ist der Fabric-Metadienst.
	fabricMetaURL = "https://meta.fabricmc.net"
	// fabricMaxBytes begrenzt jede Antwort des Metadienstes (die echten sind
	// wenige KB groß).
	fabricMaxBytes = 1 << 20
	// fabricFrist ist die Obergrenze je Anfrage (zwei Anfragen, zusammen unter
	// den 30 s, die das Fenster auf die Instanz wartet).
	fabricFrist = 12 * time.Second
)

// fabricBase und fabricClient sind für Tests austauschbar (nur dort).
var (
	fabricBase   = fabricMetaURL
	fabricClient = fabricHTTP()
)

// fabricHTTP: Anfragen enden nach fabricFrist; Weiterleitungen gehen nur
// zum selben Host und nur über HTTPS.
func fabricHTTP() *http.Client {
	return &http.Client{
		Timeout: fabricFrist,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 {
				return errors.New("zu viele Weiterleitungen")
			}
			if req.URL.Scheme != "https" || req.URL.Host != via[0].URL.Host {
				return fmt.Errorf("Weiterleitung nach %s abgelehnt", req.URL.Host)
			}
			return nil
		},
	}
}

var (
	// Minecraft-Version: Release (26.2, 1.21.4, 1.21-pre1) oder Snapshot (24w14a).
	reFabricMC = regexp.MustCompile(`^(?:\d+(?:\.\d+)+(?:[-+_][0-9A-Za-z.]+)*|\d{2}w\d{2}[a-z])$`)
	// Loader-Version: 0.20.1, 0.16.0-beta.1.
	reFabricLoader = regexp.MustCompile(`^\d+(?:\.\d+)+(?:[-+][0-9A-Za-z.]+)?$`)
	// Ordnername einer Fabric-Version (nur Zeichen ohne Pfadbedeutung).
	reFabricID = regexp.MustCompile(`^fabric-loader-\d+(?:\.\d+)+(?:[-+][0-9A-Za-z.]+)?-[0-9A-Za-z][0-9A-Za-z._+-]*$`)
)

// FabricInstalliert ist das Ergebnis von InstallFabric.
type FabricInstalliert struct {
	// ID der Version im Launcher (Ordner und Datei unter versions).
	ID string
	// Loader ist die Version des Fabric Loaders.
	Loader string
	// Neu: Die Datei wurde jetzt geschrieben; sonst lag eine passende schon da.
	Neu bool
	// Datei ist der Pfad der Profil-JSON.
	Datei string
}

// InstallFabric legt das Fabric-Loader-Profil der neuesten stabilen
// Loader-Version für die Minecraft-Version mc im .minecraft-Ordner ab (siehe
// MinecraftDir). Der Ordner muss es schon geben (Launcher einmal gestartet);
// angelegt wird nur versions\<id>. Eine vorhandene, passende Datei bleibt
// unberührt (Neu false); eine vorhandene, unbrauchbare ist ein Fehler und wird
// nicht überschrieben.
func InstallFabric(ctx context.Context, mc string) (FabricInstalliert, error) {
	return installFabric(ctx, fabricClient, fabricBase, minecraftDir(), mc)
}

// FabricVorhanden liefert die ID der neuesten Fabric-Version für mc im
// versions-Ordner (leer: keine).
func FabricVorhanden(mc string) string { return neuesteFabricID(minecraftDir(), mc) }

func installFabric(ctx context.Context, hc *http.Client, base, mcDir, mc string) (FabricInstalliert, error) {
	var out FabricInstalliert
	if !reFabricMC.MatchString(mc) || len(mc) > 40 {
		return out, fmt.Errorf("Fabric: %q ist keine Minecraft-Version", mc)
	}
	bu, err := url.Parse(base)
	if err != nil || bu.Scheme != "https" || bu.Host == "" {
		return out, errors.New("Fabric: der Metadienst muss über HTTPS erreichbar sein")
	}
	if fi, err := os.Stat(mcDir); err != nil || !fi.IsDir() {
		return out, fmt.Errorf("Fabric: Der Minecraft-Ordner %s ist nicht da (Minecraft-Launcher einmal starten).", mcDir)
	}

	loader, err := fabricNeuesterLoader(ctx, hc, base, mc)
	if err != nil {
		return out, err
	}
	id := "fabric-loader-" + loader + "-" + mc
	dir, datei, err := fabricZiel(mcDir, id)
	if err != nil {
		return out, err
	}
	out = FabricInstalliert{ID: id, Loader: loader, Datei: datei}

	// Schon da: prüfen, nie überschreiben.
	if fi, err := os.Lstat(datei); err == nil {
		if !fi.Mode().IsRegular() {
			return FabricInstalliert{}, fmt.Errorf("Fabric: %s ist keine gewöhnliche Datei und wird nicht angefasst.", datei)
		}
		data, err := os.ReadFile(datei)
		if err != nil {
			return FabricInstalliert{}, fmt.Errorf("Fabric: %s nicht lesbar: %w", datei, err)
		}
		if err := pruefeFabricProfil(data, id, mc); err != nil {
			return FabricInstalliert{}, fmt.Errorf("Fabric: Die vorhandene Datei %s ist nicht brauchbar (%v) und wird nicht überschrieben. Lösche den Ordner %s selbst, wenn sie weg soll.", datei, err, dir)
		}
		return out, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return FabricInstalliert{}, fmt.Errorf("Fabric: %s: %w", datei, err)
	}

	data, err := fabricHole(ctx, hc, base+"/v2/versions/loader/"+url.PathEscape(mc)+"/"+url.PathEscape(loader)+"/profile/json")
	if err != nil {
		return FabricInstalliert{}, err
	}
	if err := pruefeFabricProfil(data, id, mc); err != nil {
		return FabricInstalliert{}, fmt.Errorf("Fabric: Das Profil vom Metadienst ist nicht brauchbar: %w", err)
	}
	if err := fabricSchreibe(dir, datei, data); err != nil {
		return FabricInstalliert{}, err
	}
	out.Neu = true
	return out, nil
}

// fabricZiel liefert Ordner und Datei zu id und sorgt dafür, dass beide
// unter <mcDir>\versions liegen und id ein einzelner, unauffälliger
// Ordnername ist.
func fabricZiel(mcDir, id string) (dir, datei string, err error) {
	if !reFabricID.MatchString(id) {
		return "", "", fmt.Errorf("Fabric: unzulässige Versions-ID %q", id)
	}
	wurzel := filepath.Join(filepath.Clean(mcDir), "versions")
	dir = filepath.Join(wurzel, id)
	datei = filepath.Join(dir, id+".json")
	if rel, err := filepath.Rel(wurzel, datei); err != nil || rel != filepath.Join(id, id+".json") {
		return "", "", fmt.Errorf("Fabric: Zielpfad %s liegt nicht unter %s", datei, wurzel)
	}
	if fi, err := os.Lstat(dir); err == nil && (!fi.IsDir() || fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0) {
		return "", "", fmt.Errorf("Fabric: %s ist ein Verweis oder kein Ordner und wird nicht angefasst.", dir)
	}
	return dir, datei, nil
}

// fabricNeuesterLoader fragt die Loader-Versionen für mc ab und liefert die
// neueste stabile.
func fabricNeuesterLoader(ctx context.Context, hc *http.Client, base, mc string) (string, error) {
	data, err := fabricHole(ctx, hc, base+"/v2/versions/loader/"+url.PathEscape(mc))
	if err != nil {
		var se *fabricStatus
		if errors.As(err, &se) && (se.code == http.StatusNotFound || se.code == http.StatusBadRequest) {
			return "", fmt.Errorf("Fabric unterstützt Minecraft %s nicht (oder noch nicht).", mc)
		}
		return "", err
	}
	var liste []struct {
		Loader struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		} `json:"loader"`
	}
	if err := json.Unmarshal(data, &liste); err != nil {
		return "", fmt.Errorf("Fabric: Antwort des Metadienstes nicht lesbar: %w", err)
	}
	best := ""
	for _, e := range liste {
		v := e.Loader.Version
		if !e.Loader.Stable || !reFabricLoader.MatchString(v) {
			continue
		}
		if best == "" || versionVergleich(v, best) > 0 {
			best = v
		}
	}
	if best == "" {
		return "", fmt.Errorf("Für Minecraft %s gibt es (noch) keinen stabilen Fabric Loader.", mc)
	}
	return best, nil
}

// fabricStatus ist eine Antwort mit anderem Status als 200.
type fabricStatus struct{ code int }

func (e *fabricStatus) Error() string { return "HTTP " + strconv.Itoa(e.code) }

// fabricHole lädt u (höchstens fabricMaxBytes).
func fabricHole(ctx context.Context, hc *http.Client, u string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fabricFrist)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("Fabric: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Der Fabric-Metadienst ist nicht erreichbar: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Der Fabric-Metadienst antwortet mit %w", &fabricStatus{resp.StatusCode})
	}
	if resp.ContentLength > fabricMaxBytes {
		return nil, fmt.Errorf("Die Antwort des Fabric-Metadienstes ist zu groß (%d Bytes, erlaubt %d).", resp.ContentLength, fabricMaxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, fabricMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("Der Fabric-Metadienst brach ab: %w", err)
	}
	if len(data) > fabricMaxBytes {
		return nil, fmt.Errorf("Die Antwort des Fabric-Metadienstes ist zu groß (mehr als %d Bytes).", fabricMaxBytes)
	}
	return data, nil
}

// pruefeFabricProfil prüft, dass data die Profil-JSON für id (inheritsFrom
// mc) ist.
func pruefeFabricProfil(data []byte, id, mc string) error {
	var p struct {
		ID           string            `json:"id"`
		InheritsFrom string            `json:"inheritsFrom"`
		MainClass    string            `json:"mainClass"`
		Libraries    []json.RawMessage `json:"libraries"`
	}
	if err := json.Unmarshal(bytes.TrimPrefix(data, utf8BOM), &p); err != nil {
		return fmt.Errorf("kein JSON: %w", err)
	}
	switch {
	case p.ID != id:
		return fmt.Errorf("id %q statt %q", p.ID, id)
	case p.InheritsFrom != mc:
		return fmt.Errorf("inheritsFrom %q statt %q", p.InheritsFrom, mc)
	case p.MainClass == "":
		return errors.New("mainClass fehlt")
	case len(p.Libraries) == 0:
		return errors.New("keine Bibliotheken")
	}
	return nil
}

// fabricSchreibe legt datei in dir an (über eine temporäre Datei im selben
// Ordner), ohne eine vorhandene zu ersetzen. Ein dafür neu angelegter,
// leerer Ordner wird bei einem Fehler wieder entfernt.
func fabricSchreibe(dir, datei string, data []byte) error {
	_, derr := os.Stat(dir)
	neuerOrdner := errors.Is(derr, fs.ErrNotExist)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("Fabric: %s lässt sich nicht anlegen: %w", dir, err)
	}
	fehler := func(err error) error {
		if neuerOrdner {
			os.Remove(dir) // nur, wenn leer
		}
		return err
	}
	tmp, err := os.CreateTemp(dir, ".wanderwelt-fabric-*.tmp")
	if err != nil {
		return fehler(fmt.Errorf("Fabric: %w", err))
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	if werr == nil {
		werr = tmp.Sync()
	}
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(name)
		return fehler(fmt.Errorf("Fabric: %s lässt sich nicht schreiben: %w", datei, werr))
	}
	// Nie ersetzen: Hat inzwischen jemand die Datei angelegt, bleibt sie.
	if _, err := os.Lstat(datei); err == nil {
		os.Remove(name)
		return fehler(fmt.Errorf("Fabric: %s ist inzwischen entstanden und bleibt unberührt.", datei))
	}
	if err := renameRetry(name, datei); err != nil {
		os.Remove(name)
		return fehler(fmt.Errorf("Fabric: %s lässt sich nicht anlegen: %w", datei, err))
	}
	return nil
}

// neuesteFabricID liefert die neueste Fabric-Version für mc, die unter
// <mcDir>\versions mit ihrer JSON vorliegt (leer: keine).
func neuesteFabricID(mcDir, mc string) string {
	if !reFabricMC.MatchString(mc) {
		return ""
	}
	re := regexp.MustCompile(`^fabric-loader-(\d+(?:\.\d+)+(?:[-+][0-9A-Za-z.]+)?)-` + regexp.QuoteMeta(mc) + `$`)
	eintraege, err := os.ReadDir(filepath.Join(mcDir, "versions"))
	if err != nil {
		return ""
	}
	best, bestID := "", ""
	for _, e := range eintraege {
		m := re.FindStringSubmatch(e.Name())
		if m == nil || !e.IsDir() {
			continue
		}
		if fi, err := os.Stat(filepath.Join(mcDir, "versions", e.Name(), e.Name()+".json")); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if best == "" || versionVergleich(m[1], best) > 0 {
			best, bestID = m[1], e.Name()
		}
	}
	return bestID
}

// istFabricVonMC: id ist eine Fabric-Version für mc und liegt vor.
func istFabricVonMC(mcDir, id, mc string) bool {
	if !reFabricID.MatchString(id) || !strings.HasSuffix(id, "-"+mc) {
		return false
	}
	fi, err := os.Stat(filepath.Join(mcDir, "versions", id, id+".json"))
	return err == nil && fi.Mode().IsRegular()
}

// versionVergleich vergleicht Versionen wie 0.20.1 nach Zahlenteilen; ein
// Zusatz wie "-beta.1" gilt als älter als dieselbe Version ohne.
func versionVergleich(a, b string) int {
	an, as := versionTeile(a)
	bn, bs := versionTeile(b)
	for i := 0; i < max(len(an), len(bn)); i++ {
		var x, y int
		if i < len(an) {
			x = an[i]
		}
		if i < len(bn) {
			y = bn[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case as == bs:
		return 0
	case as == "":
		return 1
	case bs == "":
		return -1
	case as < bs:
		return -1
	}
	return 1
}

func versionTeile(v string) ([]int, string) {
	zusatz := ""
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v, zusatz = v[:i], v[i:]
	}
	var n []int
	for _, t := range strings.Split(v, ".") {
		x, _ := strconv.Atoi(t)
		n = append(n, x)
	}
	return n, zusatz
}
