package launcherprofile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// profileDateien sind die Profildateien des Standard-Launchers; die zweite
// gibt es bei manchen Store-Installationen.
var profileDateien = []string{"launcher_profiles.json", "launcher_profiles_microsoft_store.json"}

// storePraefix steht vor der ID eines Profils aus der Store-Datei, damit IDs
// beider Dateien nicht zusammenfallen.
const storePraefix = "store:"

const (
	latestRelease  = "latest-release"
	latestSnapshot = "latest-snapshot"
)

// stdProfilRoh ist, was das Paket aus einem Profil des Launchers liest.
// Anderes (etwa authenticationDatabase auf oberster Ebene) wird nie
// ausgewertet.
type stdProfilRoh struct {
	Name          string `json:"name"`
	LastVersionID string `json:"lastVersionId"`
	GameDir       string `json:"gameDir"`
	Type          string `json:"type"`
}

type stdDatei struct {
	Profiles map[string]json.RawMessage `json:"profiles"`
}

func erkenneStandard(o Opts) Erkannt {
	e := Erkannt{Launcher: Standard}
	mc := o.MinecraftDir
	var hinweise []string
	gesehen := map[string]bool{}

	for i, name := range profileDateien {
		var d stdDatei
		err := leseJSON(filepath.Join(mc, name), &d)
		if err != nil {
			// Die zweite Datei gibt es nur bei Store-Installationen.
			if !fehlt(err) || i == 0 {
				hinweise = append(hinweise, dateiHinweis(name, err))
			}
			if !fehlt(err) {
				e.Gefunden = true
			}
			continue
		}
		e.Gefunden = true
		praefix := ""
		if i > 0 {
			praefix = storePraefix
		}
		kaputt := 0
		for key, raw := range d.Profiles {
			var r stdProfilRoh
			if err := json.Unmarshal(raw, &r); err != nil {
				kaputt++
				continue
			}
			p := stdProfil(o, key, r)
			// Dasselbe Profil in beiden Dateien nur einmal zeigen.
			dup := p.Name + "\x00" + p.ModsOrdner + "\x00" + r.LastVersionID + "\x00" + r.Type
			if i > 0 && gesehen[dup] {
				continue
			}
			gesehen[dup] = true
			p.ID = praefix + key
			e.Profile = append(e.Profile, p)
		}
		if kaputt > 0 {
			hinweise = append(hinweise, name+": "+plural(kaputt, "Profil", "Profile")+" nicht lesbar")
		}
	}

	sort.Slice(e.Profile, func(a, b int) bool { return profilKleiner(e.Profile[a], e.Profile[b]) })
	if !e.Gefunden {
		if !istOrdner(mc) {
			hinweise = []string{"Minecraft-Ordner nicht gefunden"}
		} else {
			hinweise = []string{"launcher_profiles.json fehlt (Minecraft-Launcher einmal starten)"}
		}
	} else if !hatFabric(mc, o.Zielversion) {
		e.FabricFehlt = true
		hinweise = append(hinweise, "Fabric für "+o.Zielversion+" fehlt")
	}
	e.Hinweis = verbinde(hinweise...)
	return e
}

// stdProfil baut ein Profil aus dem Eintrag in launcher_profiles.json.
func stdProfil(o Opts, key string, r stdProfilRoh) Profil {
	p := Profil{Launcher: Standard, ID: key, Name: r.Name}

	gameDir := strings.TrimSpace(r.GameDir)
	switch {
	case gameDir == "":
		gameDir = o.MinecraftDir
		p.Geteilt = true
	case !filepath.IsAbs(gameDir):
		gameDir = filepath.Join(o.MinecraftDir, gameDir)
	}
	if sameDir(gameDir, o.MinecraftDir) {
		p.Geteilt = true
	}
	p.ModsOrdner = filepath.Join(gameDir, "mods")

	// Neueste Version/Snapshot: Das löst erst der Launcher auf.
	roh := ""
	switch {
	case r.Type == latestRelease || r.LastVersionID == latestRelease:
		roh = latestRelease
	case r.Type == latestSnapshot || r.LastVersionID == latestSnapshot:
		roh = latestSnapshot
	}
	if roh != "" {
		p.Loader = LoaderVanilla
		if p.Name == "" {
			p.Name = map[string]string{latestRelease: "Neueste Version", latestSnapshot: "Neuester Snapshot"}[roh]
		}
	} else {
		p.MCVersion, p.Loader = versionAufloesen(o.MinecraftDir, r.LastVersionID)
	}
	if p.Name == "" {
		p.Name = key
	}
	p.setzeKompat(roh, o.Zielversion)
	return p
}

// versionJSON ist, was aus versions\<id>\<id>.json gelesen wird.
type versionJSON struct {
	ID           string `json:"id"`
	InheritsFrom string `json:"inheritsFrom"`
	Libraries    []struct {
		Name string `json:"name"`
	} `json:"libraries"`
}

var (
	// fabric-loader-<loader>-<mc>, quilt-loader-<loader>-<mc>.
	reLoaderID = regexp.MustCompile(`^(fabric|quilt)-loader-\d+(?:\.\d+)+(?:[-+][0-9A-Za-z.]+)?-(\d[0-9A-Za-z.\-+_]*)$`)
	// Release (1.21.4, 26.2, 1.21-pre1, 1.20.5-rc1) oder Snapshot (24w14a).
	reMCVersion = regexp.MustCompile(`^(?:\d+(?:\.\d+)+(?:[-+_][0-9A-Za-z.]+)*|\d{2}w\d{2}[a-z])$`)
	reForgeID   = regexp.MustCompile(`^(\d+(?:\.\d+)+)-forge`)
)

// sichereID: lastVersionId ist ein Ordnername unterhalb von versions und
// darf aus der Datei heraus nicht woandershin zeigen.
func sichereID(id string) bool {
	return id != "" && id != "." && !strings.ContainsAny(id, `/\:`) && !strings.Contains(id, "..")
}

// versionAufloesen ermittelt Minecraft-Version und Loader zu einer
// lastVersionId aus dem versions-Ordner. Unbekanntes bleibt leer.
func versionAufloesen(mcDir, id string) (mc, loader string) {
	id = strings.TrimSpace(id)
	if !sichereID(id) {
		return "", ""
	}
	var v versionJSON
	geladen := leseJSON(filepath.Join(mcDir, "versions", id, id+".json"), &v) == nil

	// Loader am Namen der Version, sonst an den Bibliotheken.
	lower := strings.ToLower(id)
	if m := reLoaderID.FindStringSubmatch(id); m != nil {
		loader, mc = m[1], m[2]
	}
	switch {
	case loader != "":
	case strings.Contains(lower, "neoforge"):
		loader = LoaderNeoForge
	case strings.Contains(lower, "forge"):
		loader = LoaderForge
	}
	if loader == "" && geladen {
		for _, l := range v.Libraries {
			n := strings.ToLower(l.Name)
			switch {
			case strings.HasPrefix(n, "net.fabricmc:fabric-loader"):
				loader = LoaderFabric
			case strings.HasPrefix(n, "org.quiltmc:quilt-loader"):
				loader = LoaderQuilt
			case strings.HasPrefix(n, "net.neoforged:"):
				loader = LoaderNeoForge
			case strings.HasPrefix(n, "net.minecraftforge:"):
				loader = LoaderForge
			}
			if loader != "" {
				break
			}
		}
	}

	// Minecraft-Version: inheritsFrom ist maßgeblich.
	if geladen && v.InheritsFrom != "" {
		mc = v.InheritsFrom
	} else if mc == "" && loader == LoaderForge {
		if m := reForgeID.FindStringSubmatch(id); m != nil {
			mc = m[1]
		}
	}
	if loader == "" {
		switch {
		case geladen && v.InheritsFrom != "":
			// Eigenbau-Profil (OptiFine, ...): Loader nicht erkennbar.
		case geladen && reMCVersion.MatchString(v.ID):
			mc, loader = v.ID, LoaderVanilla
		case reMCVersion.MatchString(id):
			mc, loader = id, LoaderVanilla
		}
	}
	if !reMCVersion.MatchString(mc) {
		mc = ""
	}
	return mc, loader
}

// hatFabric: Im versions-Ordner liegt ein Fabric-Loader-Profil für mc.
func hatFabric(mcDir, mc string) bool {
	eintraege, err := os.ReadDir(filepath.Join(mcDir, "versions"))
	if err != nil {
		return false
	}
	for _, d := range eintraege {
		n := d.Name()
		if !d.IsDir() || !strings.HasPrefix(n, "fabric-loader-") || !strings.HasSuffix(n, "-"+mc) {
			continue
		}
		if istDatei(filepath.Join(mcDir, "versions", n, n+".json")) {
			return true
		}
	}
	return false
}

func sameDir(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func profilKleiner(a, b Profil) bool {
	an, bn := strings.ToLower(a.Name), strings.ToLower(b.Name)
	if an != bn {
		return an < bn
	}
	return a.ID < b.ID
}

func plural(n int, eins, mehr string) string {
	if n == 1 {
		return "1 " + eins
	}
	return strconv.Itoa(n) + " " + mehr
}
