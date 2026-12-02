// Package launcherprofile erkennt die Profile (Instanzen) der Launcher, in
// deren Mods-Ordner Wanderwelt Client-Mods legen soll: Standard-Minecraft-
// Launcher, Modrinth App und Laby Client. Das Paket liest nur: Es schreibt
// nichts in die Launcher-Daten, startet keinen Launcher und hat keine
// Oberfläche.
//
// Zu jedem Profil steht fest, ob es mit den Wanderwelt-Mods kompatibel ist
// (Fabric als Loader und genau die Zielversion von Minecraft). Nicht
// kompatible Profile bleiben in der Liste, mit Grund, damit die Oberfläche sie
// ausgegraut anzeigen kann.
//
// Zugangsdaten werden nie gelesen: Aus launcher_profiles.json wertet das
// Paket nur "profiles" aus (alles andere wird beim Parsen verworfen), vom
// Laby-Ordner nur instances.json und launcher-meta.json; launcher-tokens.json
// und der Rest bleiben ungeöffnet. Fehlt oder ist etwas kaputt, bleibt das
// Ergebnis leer und Erkannt.Hinweis sagt warum; ein Panic gibt es nicht.
package launcherprofile

import (
	"os"
	"path/filepath"
	"strings"
)

// StandardZielversion ist die Minecraft-Version, für die die Wanderwelt-Mods
// gebaut sind.
const StandardZielversion = "26.2"

// Launcher benennt einen der unterstützten Launcher.
type Launcher string

const (
	Standard Launcher = "standard" // Standard-Minecraft-Launcher
	Modrinth Launcher = "modrinth" // Modrinth App
	Laby     Launcher = "laby"     // Laby Client (LabyMod-Launcher)
)

// Loader-Namen in Profil.Loader (klein geschrieben). Leer heißt: unbekannt.
const (
	LoaderFabric   = "fabric"
	LoaderVanilla  = "vanilla"
	LoaderForge    = "forge"
	LoaderNeoForge = "neoforge"
	LoaderQuilt    = "quilt"
)

// Profil ist ein Profil bzw. eine Instanz eines Launchers.
type Profil struct {
	Launcher Launcher
	// ID ist im Launcher eindeutig (Schlüssel in launcher_profiles.json, uid
	// bei Laby, Instanz-ID bei Modrinth).
	ID   string
	Name string
	// MCVersion ist die Minecraft-Version; leer, wenn sie nicht feststeht
	// (zum Beispiel "latest-release", das erst der Launcher auflöst).
	MCVersion string
	// Loader: "fabric", "vanilla", "forge", "neoforge", "quilt" oder leer,
	// wenn unbekannt.
	Loader string
	// ModsOrdner ist der absolute Pfad des Mods-Ordners, auch wenn er noch
	// nicht existiert. Leer nur, wenn er sich nicht bestimmen lässt (Laby:
	// Loader oder Version unbekannt).
	ModsOrdner string
	// Geteilt ist wahr, wenn das Profil den gemeinsamen Standard-Spielordner
	// nutzt (kein eigenes gameDir; bei Laby die geteilte Instanz).
	Geteilt bool
	// Kompatibel: Loader ist Fabric und die Minecraft-Version ist die
	// Zielversion. Grund (deutsch) nennt sonst, was fehlt.
	Kompatibel bool
	Grund      string
	// Hinweis nennt Unsicheres zu diesem Profil, etwa einen aus dem
	// Launcher-Code abgeleiteten und nicht bestätigten Mods-Ordner.
	Hinweis string
}

// Erkannt ist das Ergebnis für einen Launcher.
type Erkannt struct {
	Launcher Launcher
	// Gefunden: Der Launcher ist auf diesem PC (mit Profilen oder
	// Instanzdatei, bei Laby/Modrinth: sein Datenordner) vorhanden.
	Gefunden bool
	Profile  []Profil
	// Hinweis nennt Auffälliges zum Launcher als Ganzes: fehlende oder
	// kaputte Dateien, nicht Auflösbares.
	Hinweis string
	// FabricFehlt (nur Standard-Launcher): Für die Zielversion ist im
	// .minecraft-Ordner kein Fabric-Loader eingerichtet. Die Oberfläche kann
	// dann anbieten, ihn zu installieren (das tut dieses Paket nicht).
	FabricFehlt bool
}

// Opts steuert Erkennen. Alle Felder sind optional; leer heißt: aus der
// Umgebung. Für Tests lassen sich alle Ordner einsetzen; ist AppData gesetzt,
// liest das Paket keine Umgebungsvariablen mehr (außer dem Ergebnis von
// os.TempDir bei einer Modrinth-Kopie, siehe TempDir).
type Opts struct {
	// Zielversion ist die Minecraft-Version der Mods (Standard
	// StandardZielversion).
	Zielversion string
	// AppData ist %APPDATA% (Roaming); Standard aus der Umgebung.
	AppData string
	// LocalAppData ist %LOCALAPPDATA%; Standard aus der Umgebung.
	LocalAppData string
	// MinecraftDir ist der .minecraft-Ordner; Standard
	// WANDERWELT_MINECRAFT_DIR, sonst AppData\.minecraft.
	MinecraftDir string
	// LabyDir ist der Datenordner des Laby-Launchers; Standard AppData\LabyMod.
	LabyDir string
	// ModrinthDir ist der Einstellungsordner der Modrinth App (mit app.db);
	// Standard THESEUS_CONFIG_DIR, sonst AppData\ModrinthApp.
	ModrinthDir string
	// TempDir nimmt die Kopie von app.db auf, falls deren WAL-Datei nicht leer
	// ist (die App läuft oder ist nicht sauber beendet worden); Standard
	// os.TempDir().
	TempDir string
}

// Erkennen liefert für jeden Launcher (in der Reihenfolge Standard, Modrinth,
// Laby) die Profile mit Kompatibilitätsprüfung.
func Erkennen(opts Opts) []Erkannt {
	o := opts.aufgeloest()
	return []Erkannt{
		erkenneStandard(o),
		erkenneModrinth(o),
		erkenneLaby(o),
	}
}

// aufgeloest füllt die leeren Felder.
func (o Opts) aufgeloest() Opts {
	if o.Zielversion == "" {
		o.Zielversion = StandardZielversion
	}
	umgebung := o.AppData == ""
	if umgebung {
		o.AppData = os.Getenv("APPDATA")
		if o.AppData == "" {
			h, _ := os.UserHomeDir()
			o.AppData = filepath.Join(h, "AppData", "Roaming")
		}
	}
	if o.LocalAppData == "" && umgebung {
		o.LocalAppData = os.Getenv("LOCALAPPDATA")
	}
	if o.MinecraftDir == "" {
		if d := os.Getenv("WANDERWELT_MINECRAFT_DIR"); umgebung && d != "" {
			o.MinecraftDir = d
		} else {
			o.MinecraftDir = filepath.Join(o.AppData, ".minecraft")
		}
	}
	if o.LabyDir == "" {
		o.LabyDir = filepath.Join(o.AppData, "LabyMod")
	}
	if o.ModrinthDir == "" {
		if d := os.Getenv("THESEUS_CONFIG_DIR"); umgebung && d != "" {
			o.ModrinthDir = d
		} else {
			o.ModrinthDir = filepath.Join(o.AppData, "ModrinthApp")
		}
	}
	if o.TempDir == "" {
		o.TempDir = os.TempDir()
	}
	return o
}

// pruefe entscheidet die Kompatibilität. roh ist der Versionstext des
// Launchers, wenn die Version nicht aufgelöst werden konnte (etwa
// "latest-release"); er erscheint dann im Grund.
func pruefe(loader, mc, roh, ziel string) (bool, string) {
	var gruende []string
	switch loader {
	case LoaderFabric:
	case "":
		gruende = append(gruende, "Loader unbekannt")
	default:
		gruende = append(gruende, "Loader: "+loaderName(loader))
	}
	switch {
	case mc == "":
		g := "Version unbekannt"
		if roh != "" {
			g += " (" + roh + ")"
		}
		gruende = append(gruende, g)
	case mc != ziel:
		gruende = append(gruende, "Minecraft "+mc+" statt "+ziel)
	}
	if len(gruende) == 0 {
		return true, ""
	}
	return false, strings.Join(gruende, ", ")
}

// loaderName ist der Anzeigename eines Loaders.
func loaderName(l string) string {
	switch l {
	case LoaderVanilla:
		return "Vanilla"
	case LoaderForge:
		return "Forge"
	case LoaderNeoForge:
		return "NeoForge"
	case LoaderQuilt:
		return "Quilt"
	case LoaderFabric:
		return "Fabric"
	}
	if l == "" {
		return "unbekannt"
	}
	return strings.ToUpper(l[:1]) + l[1:]
}

// normLoader bringt einen Loader-Text eines Launchers auf die Namen oben.
func normLoader(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "neo" {
		return LoaderNeoForge
	}
	return s
}

// setzeKompat füllt Kompatibel und Grund.
func (p *Profil) setzeKompat(roh, ziel string) {
	p.Kompatibel, p.Grund = pruefe(p.Loader, p.MCVersion, roh, ziel)
}

// verbinde fügt Texte mit "; " zusammen und lässt leere weg.
func verbinde(teile ...string) string {
	var out []string
	for _, t := range teile {
		if t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, "; ")
}
