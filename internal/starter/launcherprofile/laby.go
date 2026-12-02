package launcherprofile

import (
	"path/filepath"
	"sort"
	"strings"
)

// Aus dem Laby-Ordner liest das Paket nur diese beiden Dateien. Alles andere
// dort (vor allem launcher-tokens.json mit Zugangsdaten) bleibt ungeöffnet.
const (
	labyInstanzen = "instances.json"
	labyMeta      = "launcher-meta.json"
)

// labyInstanz ist, was aus einer Instanz in instances.json gelesen wird
// (ohne Statistik und Sitzungen).
type labyInstanz struct {
	UID        string `json:"uid"`
	Name       string `json:"name"`
	Components []struct {
		UID     string `json:"uid"`
		Version string `json:"version"`
	} `json:"components"`
	LabyModLoader         string `json:"labyModLoader"`
	SeparateGameDirectory bool   `json:"separateGameDirectory"`
	GameDirectory         string `json:"gameDirectory"`
}

type labyDatei struct {
	Instances []labyInstanz `json:"instances"`
}

func erkenneLaby(o Opts) Erkannt {
	e := Erkannt{Launcher: Laby}
	e.Gefunden = istOrdner(o.LabyDir) ||
		(o.LocalAppData != "" && istOrdner(filepath.Join(o.LocalAppData, "Programs", "LabyModLauncher")))
	if !e.Gefunden {
		e.Hinweis = "Laby Client nicht gefunden"
		return e
	}

	var d labyDatei
	if err := leseJSON(filepath.Join(o.LabyDir, labyInstanzen), &d); err != nil {
		if fehlt(err) {
			e.Hinweis = "keine Instanzen (Laby Client einmal starten)"
		} else {
			e.Hinweis = dateiHinweis(labyInstanzen, err)
		}
		return e
	}

	defaultVersion := ""
	var metaGelesen bool
	for _, in := range d.Instances {
		if in.UID == "" {
			continue
		}
		p := Profil{
			Launcher: Laby,
			ID:       in.UID,
			Name:     in.Name,
			Loader:   normLoader(in.LabyModLoader),
			Geteilt:  !in.SeparateGameDirectory,
		}
		if p.Name == "" {
			p.Name = in.UID
		}
		roh := ""
		for _, c := range in.Components {
			if c.UID == "net.minecraft" {
				roh = strings.TrimSpace(c.Version)
			}
		}
		if reMCVersion.MatchString(roh) {
			p.MCVersion, roh = roh, ""
		} else if roh == latestRelease || roh == latestSnapshot {
			// Erst der Launcher löst "latest-release" auf; bei Laby ist die
			// Auflösung nirgends belegt. launcher-meta.json nennt nur die
			// Standardversion des Launchers, das wird nur als Hinweis gezeigt.
			if !metaGelesen {
				metaGelesen = true
				var m struct {
					DefaultVersion string `json:"defaultVersion"`
				}
				if leseJSON(filepath.Join(o.LabyDir, labyMeta), &m) == nil && reMCVersion.MatchString(m.DefaultVersion) {
					defaultVersion = m.DefaultVersion
				}
			}
			p.Hinweis = roh + " ist nicht aufgelöst"
			if defaultVersion != "" {
				p.Hinweis += "; " + labyMeta + " nennt defaultVersion " + defaultVersion + " (unbestätigt, nicht übernommen)"
			}
		}

		spielordner, abgeleitet := "", ""
		switch {
		case in.SeparateGameDirectory && strings.TrimSpace(in.GameDirectory) != "":
			spielordner = in.GameDirectory
		case in.SeparateGameDirectory:
			spielordner = filepath.Join(o.LabyDir, "instances", in.UID, "game")
			abgeleitet = "Spielordner der Instanz aus dem Muster instances\\<uid>\\game abgeleitet (unbestätigt)"
		default:
			spielordner = o.MinecraftDir
			abgeleitet = "Geteilte Instanz: Spielordner = .minecraft aus dem Launcher-Code abgeleitet (unbestätigt)"
		}
		// Loader und Version stecken im Pfad: <spielordner>\labymod-neo\<loader>\<mc>\mods.
		if p.Loader != "" && p.MCVersion != "" && sichereID(p.Loader) {
			p.ModsOrdner = filepath.Join(spielordner, "labymod-neo", p.Loader, p.MCVersion, "mods")
			if abgeleitet != "" {
				p.Hinweis = verbinde(p.Hinweis, abgeleitet)
			}
		} else {
			p.Hinweis = verbinde(p.Hinweis, "Mods-Ordner nicht bestimmbar (Loader oder Version unbekannt)")
		}

		p.setzeKompat(roh, o.Zielversion)
		e.Profile = append(e.Profile, p)
	}
	sort.Slice(e.Profile, func(a, b int) bool { return profilKleiner(e.Profile[a], e.Profile[b]) })
	if len(e.Profile) == 0 {
		e.Hinweis = "keine Instanzen"
	}
	return e
}
