package api

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Katalog der Client-Mods (Manifest-Abschnitt client_mods, optional): die
// kuratierte Liste der Mods, die der Starter dem Spieler in den Mods-Ordner
// seines Launcher-Profils legen darf (Reiter „Client-Mods“, Paket
// internal/starter/modlib). Der Koordinator prüft den Abschnitt streng beim
// Lesen des Manifests (LoadManifest) und liefert wanderwelt:-Einträge nur
// aus, wenn Datei, Hash und Größe stimmen; der Starter prüft jeden Eintrag
// beim Empfang noch einmal.

// Werte von ClientMod.Kategorie.
const (
	KategorieKern       = "kern"
	KategorieRender     = "render"
	KategorieShader     = "shader"
	KategorieWanderwelt = "wanderwelt"
)

// Werte von ClientMod.Bedingung und .Voreinstellung.
const (
	BedingungNvidia = "nvidia"

	VoreinstellungAn  = "an"
	VoreinstellungAus = "aus"
)

// LoaderFabric ist der einzige Loader der Client-Mods.
const LoaderFabric = "fabric"

// Grenzen des Abschnitts client_mods.
const (
	MaxClientMods = 64
	// MaxClientModBytes: größer darf keine Mod-Datei sein (Obergrenze auch
	// für size im Katalog).
	MaxClientModBytes int64 = 128 << 20
	// ModrinthCDN ist der einzige erlaubte https-Host einer Mod-URL.
	ModrinthCDN = "cdn.modrinth.com"

	maxClientModText = 400
	maxClientModName = 80
	maxClientModVer  = 64
	maxClientModDeps = 16
)

// ClientMod ist ein Eintrag des Katalogs. URL: https://cdn.modrinth.com/…
// (nur dieser Host) oder wanderwelt:<datei> (der Koordinator liefert die
// Datei selbst aus). SHA512 ist Pflicht (128 Hex-Zeichen, ohne Präfix);
// die Dateigröße steht in Size. AbhaengigVon nennt Katalog-IDs, die mit
// installiert werden müssen. ModID ist die Fabric-Mod-ID aus der
// fabric.mod.json der Datei (für die Erkennung fremder Versionen derselben
// Mod).
type ClientMod struct {
	ID             string   `json:"id" yaml:"id"`
	Name           string   `json:"name" yaml:"name"`
	Beschreibung   string   `json:"beschreibung,omitempty" yaml:"beschreibung,omitempty"`
	Kategorie      string   `json:"kategorie" yaml:"kategorie"`
	MCVersion      string   `json:"mc_version" yaml:"mc_version"`
	Version        string   `json:"version" yaml:"version"`
	URL            string   `json:"url" yaml:"url"`
	SHA512         string   `json:"sha512" yaml:"sha512"`
	Size           int64    `json:"size,omitempty" yaml:"size,omitempty"`
	AbhaengigVon   []string `json:"abhaengig_von,omitempty" yaml:"abhaengig_von,omitempty"`
	Bedingung      string   `json:"bedingung,omitempty" yaml:"bedingung,omitempty"`
	Voreinstellung string   `json:"voreinstellung,omitempty" yaml:"voreinstellung,omitempty"`
	Hinweis        string   `json:"hinweis,omitempty" yaml:"hinweis,omitempty"`
	ModID          string   `json:"mod_id" yaml:"mod_id"`
	Loader         string   `json:"loader,omitempty" yaml:"loader,omitempty"`
}

// ValidClientModID: Katalog-ID, 1–40 Zeichen aus a-z, 0-9, "-" und "_",
// beginnend mit Buchstabe oder Ziffer.
func ValidClientModID(id string) bool {
	if id == "" || len(id) > 40 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		ok := 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || (i > 0 && (c == '-' || c == '_'))
		if !ok {
			return false
		}
	}
	return true
}

// validFabricModID: die Regel von Fabric (2–64 Zeichen, a-z 0-9 - _,
// beginnt mit einem Buchstaben).
func validFabricModID(id string) bool {
	if len(id) < 2 || len(id) > 64 || id[0] < 'a' || id[0] > 'z' {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !('a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// ValidModFileName ist die Whitelist für Dateinamen, die der Starter im
// Mods-Ordner anlegt oder anfasst: 5–150 Zeichen aus A-Z a-z 0-9 . _ + -,
// Endung ".jar", kein Punkt am Anfang, kein "..".
func ValidModFileName(n string) bool {
	if len(n) < 5 || len(n) > 150 || n[0] == '.' || strings.Contains(n, "..") || !strings.HasSuffix(n, ".jar") {
		return false
	}
	for i := 0; i < len(n); i++ {
		c := n[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '.' || c == '_' || c == '+' || c == '-') {
			return false
		}
	}
	return true
}

// ClientModDatei liefert den Dateinamen, unter dem die Datei im Mods-Ordner
// liegen soll: der letzte Teil der URL (bei Modrinth URL-dekodiert, aus "%2B"
// wird "+"). Fehler, wenn die URL nicht erlaubt ist oder der Name die
// Whitelist (ValidModFileName) nicht erfüllt.
func ClientModDatei(m ClientMod) (string, error) {
	if rest, ok := cutScheme(m.URL, "wanderwelt"); ok {
		if !ValidArtifactFileName(rest) || !ValidModFileName(rest) {
			return "", fmt.Errorf("url %q: Dateiname nicht erlaubt (erwartet: A-Z a-z 0-9 . _ + - mit Endung .jar)", m.URL)
		}
		return rest, nil
	}
	u, err := checkModrinthURL(m.URL)
	if err != nil {
		return "", err
	}
	name := u.Path[strings.LastIndexByte(u.Path, '/')+1:] // u.Path ist schon dekodiert
	if !ValidModFileName(name) {
		return "", fmt.Errorf("url %q: Dateiname %q nicht erlaubt (erwartet: A-Z a-z 0-9 . _ + - mit Endung .jar)", m.URL, name)
	}
	return name, nil
}

func cutScheme(raw, scheme string) (string, bool) {
	s, rest, ok := strings.Cut(raw, ":")
	if !ok || !strings.EqualFold(s, scheme) {
		return "", false
	}
	return rest, true
}

// checkModrinthURL prüft https://cdn.modrinth.com/data/…: genau dieser Host,
// kein Port, keine Anmeldedaten, keine Abfrage, kein Fragment, Pfad unter
// /data/ ohne "." und ".." (auch nicht kodiert) und mit Endung .jar.
func checkModrinthURL(raw string) (*url.URL, error) {
	if strings.ContainsAny(raw, "\\ \t\r\n") || strings.TrimSpace(raw) != raw {
		return nil, fmt.Errorf("url %q enthält unerlaubte Zeichen", raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("url %q: %v", raw, err)
	}
	switch {
	case u.Scheme != "https":
		return nil, fmt.Errorf("url %q: erwartet https://%s/… oder wanderwelt:<datei>", raw, ModrinthCDN)
	case u.Host != ModrinthCDN || u.Hostname() != ModrinthCDN:
		return nil, fmt.Errorf("url %q: nur der Host %s ist erlaubt", raw, ModrinthCDN)
	case u.User != nil, u.RawQuery != "", u.ForceQuery, u.Fragment != "", u.Opaque != "":
		return nil, fmt.Errorf("url %q: Anmeldedaten, Abfrage und Fragment sind nicht erlaubt", raw)
	case !strings.HasPrefix(u.Path, "/data/"):
		return nil, fmt.Errorf("url %q: der Pfad muss unter /data/ liegen", raw)
	}
	for _, seg := range strings.Split(u.Path, "/")[1:] {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `\`) {
			return nil, fmt.Errorf("url %q: Pfad mit leerem Teil, . oder ..", raw)
		}
	}
	return u, nil
}

// NormalizeClientMod bringt einen Eintrag in die Normalform: Leerzeichen
// am Rand entfernt, sha512 klein geschrieben (ein "sha512:" davor fällt weg),
// leere Voreinstellung = aus, leerer Loader = fabric. Geprüft wird nicht.
func NormalizeClientMod(m ClientMod) ClientMod {
	m.ID = strings.TrimSpace(m.ID)
	m.Name = strings.TrimSpace(m.Name)
	m.Beschreibung = strings.TrimSpace(m.Beschreibung)
	m.Hinweis = strings.TrimSpace(m.Hinweis)
	m.Kategorie = strings.TrimSpace(m.Kategorie)
	m.URL = strings.TrimSpace(m.URL)
	m.ModID = strings.TrimSpace(m.ModID)
	m.SHA512 = strings.ToLower(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(m.SHA512)), "sha512:"))
	if m.Voreinstellung == "" {
		m.Voreinstellung = VoreinstellungAus
	}
	if m.Loader == "" {
		m.Loader = LoaderFabric
	}
	return m
}

// ValidateClientMod prüft einen Eintrag (nach NormalizeClientMod), ohne die
// Bezüge zu anderen Einträgen. hashPflicht false: sha512 und size dürfen
// fehlen (Platzhalter im eingebauten Rückfall-Katalog des Starters); steht
// sha512 da, wird es geprüft.
func ValidateClientMod(m ClientMod, hashPflicht bool) error {
	if !ValidClientModID(m.ID) {
		return fmt.Errorf("id %q: erwartet 1–40 Zeichen aus a-z, 0-9, - und _", m.ID)
	}
	if err := validText("name", m.Name, maxClientModName, true); err != nil {
		return err
	}
	if err := validText("beschreibung", m.Beschreibung, maxClientModText, false); err != nil {
		return err
	}
	if err := validText("hinweis", m.Hinweis, maxClientModText, false); err != nil {
		return err
	}
	switch m.Kategorie {
	case KategorieKern, KategorieRender, KategorieShader, KategorieWanderwelt:
	default:
		return fmt.Errorf("kategorie %q unbekannt (erlaubt: kern, render, shader, wanderwelt)", m.Kategorie)
	}
	if m.MCVersion == "" || len(m.MCVersion) > 20 || !safeVersion(m.MCVersion) {
		return fmt.Errorf("mc_version %q: erwartet z. B. \"26.2\"", m.MCVersion)
	}
	if m.Version == "" || len(m.Version) > maxClientModVer || !safeVersion(m.Version) {
		return fmt.Errorf("version %q: 1–%d Zeichen aus A-Z a-z 0-9 . _ + - erwartet", m.Version, maxClientModVer)
	}
	if m.Loader != LoaderFabric {
		return fmt.Errorf("loader %q unbekannt (erlaubt: fabric)", m.Loader)
	}
	if !validFabricModID(m.ModID) {
		return fmt.Errorf("mod_id %q: erwartet die Fabric-Mod-ID (2–64 Zeichen a-z 0-9 - _, beginnt mit Buchstabe)", m.ModID)
	}
	switch m.Bedingung {
	case "", BedingungNvidia:
	default:
		return fmt.Errorf("bedingung %q unbekannt (erlaubt: leer, nvidia)", m.Bedingung)
	}
	switch m.Voreinstellung {
	case VoreinstellungAn, VoreinstellungAus:
	default:
		return fmt.Errorf("voreinstellung %q unbekannt (erlaubt: an, aus)", m.Voreinstellung)
	}
	if len(m.AbhaengigVon) > maxClientModDeps {
		return fmt.Errorf("abhaengig_von: höchstens %d Einträge", maxClientModDeps)
	}
	seen := map[string]bool{}
	for _, d := range m.AbhaengigVon {
		switch {
		case !ValidClientModID(d):
			return fmt.Errorf("abhaengig_von: %q ist keine Katalog-ID", d)
		case d == m.ID:
			return fmt.Errorf("abhaengig_von: %q hängt von sich selbst ab", d)
		case seen[d]:
			return fmt.Errorf("abhaengig_von: %q steht doppelt", d)
		}
		seen[d] = true
	}
	if _, err := ClientModDatei(m); err != nil {
		return err
	}
	if m.Size < 0 || m.Size > MaxClientModBytes {
		return fmt.Errorf("size %d: erlaubt sind 0 bis %d Bytes", m.Size, MaxClientModBytes)
	}
	if m.SHA512 != "" {
		if !validHex(m.SHA512, 128) {
			return fmt.Errorf("sha512 %q: erwartet 128 Hex-Zeichen", m.SHA512)
		}
	} else if hashPflicht {
		return fmt.Errorf("sha512 fehlt (Pflicht)")
	}
	if hashPflicht && m.Size <= 0 && !strings.HasPrefix(strings.ToLower(m.URL), "wanderwelt:") {
		return fmt.Errorf("size fehlt (Pflicht bei https-Einträgen)")
	}
	return nil
}

// ValidateClientMods prüft den Abschnitt client_mods (nach NormalizeClientMod
// jedes Eintrags): höchstens MaxClientMods Einträge, jeder gültig, IDs und
// Mod-IDs eindeutig, jede Abhängigkeit nennt einen Eintrag der Liste, keine
// Kreise. Die Meldung nennt den ersten Fehler mit der laufenden Nummer.
func ValidateClientMods(list []ClientMod) error { return validateClientMods(list, true) }

// ValidateClientModsOhneHash wie ValidateClientMods, aber sha512 und size
// dürfen fehlen (der eingebaute Rückfall-Katalog des Starters nennt für
// Dateien vom Koordinator noch keinen Hash).
func ValidateClientModsOhneHash(list []ClientMod) error { return validateClientMods(list, false) }

func validateClientMods(list []ClientMod, hashPflicht bool) error {
	if len(list) > MaxClientMods {
		return fmt.Errorf("client_mods: höchstens %d Einträge erlaubt, im Manifest stehen %d", MaxClientMods, len(list))
	}
	byID := make(map[string]*ClientMod, len(list))
	modIDs := map[string]string{}
	for i := range list {
		m := &list[i]
		fail := func(err error) error { return fmt.Errorf("client_mods[%d] (%s): %w", i+1, m.ID, err) }
		if err := ValidateClientMod(*m, hashPflicht); err != nil {
			return fail(err)
		}
		if byID[m.ID] != nil {
			return fail(fmt.Errorf("id steht doppelt im Manifest"))
		}
		if other, ok := modIDs[m.ModID]; ok {
			return fail(fmt.Errorf("mod_id %q gehört schon zu %q", m.ModID, other))
		}
		byID[m.ID] = m
		modIDs[m.ModID] = m.ID
	}
	for i := range list {
		for _, d := range list[i].AbhaengigVon {
			if byID[d] == nil {
				return fmt.Errorf("client_mods[%d] (%s): abhaengig_von nennt %q, das es nicht gibt", i+1, list[i].ID, d)
			}
		}
	}
	// Kreise: Tiefensuche.
	state := map[string]int{} // 1 aktiv, 2 fertig
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("client_mods: Abhängigkeiten von %q bilden einen Kreis", id)
		case 2:
			return nil
		}
		state[id] = 1
		for _, d := range byID[id].AbhaengigVon {
			if err := visit(d); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	for i := range list {
		if err := visit(list[i].ID); err != nil {
			return err
		}
	}
	return nil
}

func validText(feld, s string, max int, pflicht bool) error {
	if s == "" {
		if pflicht {
			return fmt.Errorf("%s fehlt", feld)
		}
		return nil
	}
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return fmt.Errorf("%s: höchstens %d Zeichen (UTF-8)", feld, max)
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return fmt.Errorf("%s enthält ein Steuerzeichen", feld)
		}
	}
	return nil
}

func safeVersion(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '.' || c == '_' || c == '+' || c == '-') {
			return false
		}
	}
	return true
}

func validHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}
