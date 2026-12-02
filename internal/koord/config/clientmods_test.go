package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Der Abschnitt client_mods des Versions-Manifests wird streng gelesen: ein
// ungültiger Eintrag, ein unbekanntes Feld, ein fremder Host oder ein
// fehlender Hash lässt das ganze Manifest ablehnen (beim Neuladen gilt dann
// das bisherige weiter).
func TestLoadManifestClientMods(t *testing.T) {
	h := strings.Repeat("ab", 64)
	eintrag := func(extra string) string {
		return `  - id: sodium
    name: Sodium
    beschreibung: Schneller
    kategorie: kern
    mc_version: "26.2"
    version: "0.9.2"
    url: "https://cdn.modrinth.com/data/AANobbMI/versions/xJZxADzI/sodium-fabric-0.9.2%2Bmc26.2.jar"
    sha512: "` + h + `"
    size: 1885572
    mod_id: sodium
` + extra
	}
	write := func(yaml string) string {
		p := filepath.Join(t.TempDir(), "manifest.yaml")
		if err := os.WriteFile(p, []byte("minecraft_version: \"26.2\"\n"+yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// Ohne Abschnitt wie bisher.
	m, err := LoadManifest(write(""))
	if err != nil || len(m.ClientMods) != 0 {
		t.Fatalf("ohne client_mods: %v %+v", err, m)
	}

	m, err = LoadManifest(write("client_mods:\n" + eintrag("") + `  - id: lodsync
    name: lodsync
    kategorie: wanderwelt
    mc_version: "26.2"
    version: "0.2.0"
    url: "wanderwelt:wanderwelt-lodsync-26.2-0.2.0.jar"
    sha512: "` + strings.ToUpper(h) + `"
    mod_id: wanderwelt-lodsync
    abhaengig_von: [sodium]
    voreinstellung: an
    bedingung: nvidia
    hinweis: Nur ein Test
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.ClientMods) != 2 {
		t.Fatalf("%d Einträge", len(m.ClientMods))
	}
	a, b := m.ClientMods[0], m.ClientMods[1]
	if a.ID != "sodium" || a.Size != 1885572 || a.Loader != "fabric" || a.Voreinstellung != "aus" || a.SHA512 != h {
		t.Errorf("sodium (normalisiert): %+v", a)
	}
	if b.SHA512 != h || b.Bedingung != "nvidia" || b.Voreinstellung != "an" || len(b.AbhaengigVon) != 1 || b.Hinweis != "Nur ein Test" {
		t.Errorf("lodsync: %+v", b)
	}

	bad := map[string]string{
		"unbekanntes Feld":      "client_mods:\n" + eintrag("    neu: 1\n"),
		"unbekannter Host":      "client_mods:\n" + strings.Replace(eintrag(""), "cdn.modrinth.com", "example.org", 1),
		"http":                  "client_mods:\n" + strings.Replace(eintrag(""), "https://", "http://", 1),
		"Hash fehlt":            "client_mods:\n" + strings.Replace(eintrag(""), "    sha512: \""+h+"\"\n", "", 1),
		"Hash zu kurz":          "client_mods:\n" + strings.Replace(eintrag(""), h, h[:100], 1),
		"Größe fehlt":           "client_mods:\n" + strings.Replace(eintrag(""), "    size: 1885572\n", "", 1),
		"Kategorie":             "client_mods:\n" + strings.Replace(eintrag(""), "kategorie: kern", "kategorie: magie", 1),
		"Pfad in URL":           "client_mods:\n" + strings.Replace(eintrag(""), "versions/xJZxADzI/sodium", "versions/../../../etc/sodium", 1),
		"wanderwelt mit Pfad":   "client_mods:\n" + strings.Replace(eintrag(""), "https://cdn.modrinth.com/data/AANobbMI/versions/xJZxADzI/sodium-fabric-0.9.2%2Bmc26.2.jar", "wanderwelt:../x.jar", 1),
		"Abhängigkeit fehlt":    "client_mods:\n" + eintrag("    abhaengig_von: [nichts]\n"),
		"doppelte ID":           "client_mods:\n" + eintrag("") + eintrag(""),
		"kein Eintrag (String)": "client_mods:\n  - sodium\n",
		"kein Liste":            "client_mods: sodium\n",
	}
	for name, y := range bad {
		_, err := LoadManifest(write(y))
		if err == nil {
			t.Errorf("%s: kein Fehler", name)
			continue
		}
		if name != "unbekanntes Feld" && name != "kein Eintrag (String)" && name != "kein Liste" && !strings.Contains(err.Error(), "client_mods[") {
			t.Errorf("%s: Meldung ohne Eintragsnummer: %v", name, err)
		}
	}
	// Die Meldung nennt den ungültigen Eintrag.
	if _, err := LoadManifest(write("client_mods:\n" + eintrag("") + strings.Replace(eintrag(""), "id: sodium", "id: zwei", 1) + strings.Replace(strings.Replace(eintrag(""), "id: sodium", "id: drei", 1), "mod_id: sodium", "mod_id: dreimod", 1) +
		"    hinweis: x\n    voreinstellung: vielleicht\n")); err == nil || !strings.Contains(err.Error(), "client_mods[2]") {
		t.Errorf("Eintragsnummer: %v", err)
	}
}
