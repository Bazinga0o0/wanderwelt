package api

import (
	"strings"
	"testing"
)

func gueltigerEintrag() ClientMod {
	return NormalizeClientMod(ClientMod{
		ID: "sodium", Name: "Sodium", Beschreibung: "Schneller", Kategorie: KategorieKern, MCVersion: "26.2", Version: "0.9.2",
		URL:    "https://cdn.modrinth.com/data/AANobbMI/versions/xJZxADzI/sodium-fabric-0.9.2%2Bmc26.2.jar",
		SHA512: strings.Repeat("AB", 64), Size: 1885572, AbhaengigVon: []string{"fabric-api"}, ModID: "sodium",
	})
}

func TestNormalizeClientMod(t *testing.T) {
	m := gueltigerEintrag()
	if m.SHA512 != strings.Repeat("ab", 64) || m.Voreinstellung != VoreinstellungAus || m.Loader != LoaderFabric {
		t.Errorf("Normalform: %+v", m)
	}
	m = NormalizeClientMod(ClientMod{SHA512: "  SHA512:" + strings.Repeat("CD", 64) + " ", ID: " x "})
	if m.SHA512 != strings.Repeat("cd", 64) || m.ID != "x" {
		t.Errorf("Präfix/Leerzeichen: %+v", m)
	}
}

func TestValidateClientModGueltig(t *testing.T) {
	if err := ValidateClientMod(gueltigerEintrag(), true); err != nil {
		t.Fatal(err)
	}
	m := gueltigerEintrag()
	m.URL, m.Size = "wanderwelt:wanderwelt-lodsync-26.2-0.2.0.jar", 0
	if err := ValidateClientMod(m, true); err != nil {
		t.Errorf("wanderwelt: ohne size erlaubt: %v", err)
	}
	m.SHA512 = ""
	if err := ValidateClientMod(m, true); err == nil {
		t.Error("ohne Hash angenommen")
	}
	if err := ValidateClientMod(m, false); err != nil {
		t.Errorf("Platzhalter ohne Hash: %v", err)
	}
	m.SHA512 = "xyz"
	if err := ValidateClientMod(m, false); err == nil {
		t.Error("kaputter Hash als Platzhalter angenommen")
	}
}

func TestValidateClientModAbgelehnt(t *testing.T) {
	cdn := "https://cdn.modrinth.com/data/AANobbMI/versions/xJZxADzI/"
	cases := map[string]func(m *ClientMod){
		"ID leer":               func(m *ClientMod) { m.ID = "" },
		"ID Großbuchstaben":     func(m *ClientMod) { m.ID = "Sodium" },
		"ID Pfad":               func(m *ClientMod) { m.ID = "../x" },
		"ID zu lang":            func(m *ClientMod) { m.ID = strings.Repeat("a", 41) },
		"ID Unicode":            func(m *ClientMod) { m.ID = "sodiüm" },
		"Name leer":             func(m *ClientMod) { m.Name = "" },
		"Name Steuerzeichen":    func(m *ClientMod) { m.Name = "a\x00b" },
		"Name zu lang":          func(m *ClientMod) { m.Name = strings.Repeat("ä", 81) },
		"Beschreibung lang":     func(m *ClientMod) { m.Beschreibung = strings.Repeat("a", 401) },
		"Hinweis Zeilenumbruch": func(m *ClientMod) { m.Hinweis = "a\nb" },
		"Kategorie":             func(m *ClientMod) { m.Kategorie = "x" },
		"MC-Version leer":       func(m *ClientMod) { m.MCVersion = "" },
		"MC-Version Pfad":       func(m *ClientMod) { m.MCVersion = "../26" },
		"Version leer":          func(m *ClientMod) { m.Version = "" },
		"Version Leerzeichen":   func(m *ClientMod) { m.Version = "1 2" },
		"Loader":                func(m *ClientMod) { m.Loader = "forge" },
		"Mod-ID leer":           func(m *ClientMod) { m.ModID = "" },
		"Mod-ID Ziffer vorn":    func(m *ClientMod) { m.ModID = "1mod" },
		"Mod-ID Groß":           func(m *ClientMod) { m.ModID = "Sodium" },
		"Mod-ID kurz":           func(m *ClientMod) { m.ModID = "a" },
		"Bedingung":             func(m *ClientMod) { m.Bedingung = "amd" },
		"Voreinstellung":        func(m *ClientMod) { m.Voreinstellung = "ja" },
		"Abhängigkeit ungültig": func(m *ClientMod) { m.AbhaengigVon = []string{"../x"} },
		"Abhängigkeit selbst":   func(m *ClientMod) { m.AbhaengigVon = []string{"sodium"} },
		"Abhängigkeit doppelt":  func(m *ClientMod) { m.AbhaengigVon = []string{"a", "a"} },
		"zu viele Abhängige": func(m *ClientMod) {
			for i := range 17 {
				m.AbhaengigVon = append(m.AbhaengigVon, "d"+strings.Repeat("x", i))
			}
		},
		"Hash fehlt":                  func(m *ClientMod) { m.SHA512 = "" },
		"Hash kurz":                   func(m *ClientMod) { m.SHA512 = strings.Repeat("a", 127) },
		"Hash kein Hex":               func(m *ClientMod) { m.SHA512 = strings.Repeat("g", 128) },
		"Größe fehlt (https)":         func(m *ClientMod) { m.Size = 0 },
		"Größe negativ":               func(m *ClientMod) { m.Size = -1 },
		"Größe zu groß":               func(m *ClientMod) { m.Size = MaxClientModBytes + 1 },
		"http":                        func(m *ClientMod) { m.URL = strings.Replace(m.URL, "https", "http", 1) },
		"anderer Host":                func(m *ClientMod) { m.URL = "https://example.org/data/x/sodium.jar" },
		"Unterhost":                   func(m *ClientMod) { m.URL = "https://a.cdn.modrinth.com/data/x/sodium.jar" },
		"Host als Pfad":               func(m *ClientMod) { m.URL = "https://example.org/cdn.modrinth.com/data/x.jar" },
		"Host mit @":                  func(m *ClientMod) { m.URL = "https://cdn.modrinth.com@example.org/data/x.jar" },
		"Host mit Anmeldedaten":       func(m *ClientMod) { m.URL = "https://user:pw@cdn.modrinth.com/data/x.jar" },
		"Host mit Port":               func(m *ClientMod) { m.URL = "https://cdn.modrinth.com:443/data/x.jar" },
		"Host groß":                   func(m *ClientMod) { m.URL = "https://CDN.MODRINTH.COM/data/x.jar" },
		"Abfrage":                     func(m *ClientMod) { m.URL = cdn + "x.jar?a=b" },
		"Fragment":                    func(m *ClientMod) { m.URL = cdn + "x.jar#a" },
		"Pfad nicht unter data":       func(m *ClientMod) { m.URL = "https://cdn.modrinth.com/x/sodium.jar" },
		"Pfad ..":                     func(m *ClientMod) { m.URL = cdn + "../x.jar" },
		"Pfad %2e%2e":                 func(m *ClientMod) { m.URL = cdn + "%2e%2e/x.jar" },
		"Pfad %2F":                    func(m *ClientMod) { m.URL = cdn + "a%2F..%2Fx.jar" },
		"Pfad Backslash":              func(m *ClientMod) { m.URL = cdn + `a\x.jar` },
		"Pfad %5C":                    func(m *ClientMod) { m.URL = cdn + "a%5Cx.jar" },
		"Pfad doppelter Schrägstrich": func(m *ClientMod) { m.URL = cdn + "/x.jar" },
		"Laufwerk":                    func(m *ClientMod) { m.URL = cdn + "C%3Ax.jar" },
		"Endung":                      func(m *ClientMod) { m.URL = cdn + "x.exe" },
		"Endung nach %00":             func(m *ClientMod) { m.URL = cdn + "x.jar%00.exe" },
		"Unicode im Dateinamen":       func(m *ClientMod) { m.URL = cdn + "s%C3%B6dium.jar" },
		"Leerzeichen":                 func(m *ClientMod) { m.URL = cdn + "a%20b.jar" },
		"file":                        func(m *ClientMod) { m.URL = "file:///c:/x.jar" },
		"ftp":                         func(m *ClientMod) { m.URL = "ftp://cdn.modrinth.com/data/x.jar" },
		"javascript":                  func(m *ClientMod) { m.URL = "javascript:alert(1)" },
		"leere URL":                   func(m *ClientMod) { m.URL = "" },
		"wanderwelt Pfad ..":          func(m *ClientMod) { m.URL = "wanderwelt:../x.jar" },
		"wanderwelt Pfad /":           func(m *ClientMod) { m.URL = "wanderwelt:a/b.jar" },
		"wanderwelt Pfad \\":          func(m *ClientMod) { m.URL = `wanderwelt:a\b.jar` },
		"wanderwelt Laufwerk":         func(m *ClientMod) { m.URL = "wanderwelt:C:x.jar" },
		"wanderwelt absolut":          func(m *ClientMod) { m.URL = "wanderwelt:/x.jar" },
		"wanderwelt Unicode":          func(m *ClientMod) { m.URL = "wanderwelt:ä.jar" },
		"wanderwelt Endung":           func(m *ClientMod) { m.URL = "wanderwelt:x.exe" },
		"wanderwelt leer":             func(m *ClientMod) { m.URL = "wanderwelt:" },
		"wanderwelt Punkt":            func(m *ClientMod) { m.URL = "wanderwelt:.jar" },
		"wanderwelt lang":             func(m *ClientMod) { m.URL = "wanderwelt:" + strings.Repeat("a", 130) + ".jar" },
	}
	for name, mut := range cases {
		m := gueltigerEintrag()
		mut(&m)
		if err := ValidateClientMod(NormalizeClientMod(m), true); err == nil {
			t.Errorf("%s: angenommen (%+v)", name, m)
		}
	}
}

// Ohne Normalisieren (Leerzeichen am Rand, Zeilenumbruch) lehnt die Prüfung selbst ab.
func TestValidateClientModOhneNormalisierung(t *testing.T) {
	for _, u := range []string{" https://cdn.modrinth.com/data/a/x.jar", "https://cdn.modrinth.com/data/a/x.jar\n", "https://cdn.modrinth.com/data/a/x.jar "} {
		m := gueltigerEintrag()
		m.URL = u
		if err := ValidateClientMod(m, true); err == nil {
			t.Errorf("%q angenommen", u)
		}
	}
}

func TestClientModDatei(t *testing.T) {
	m := gueltigerEintrag()
	if n, err := ClientModDatei(m); err != nil || n != "sodium-fabric-0.9.2+mc26.2.jar" {
		t.Errorf("Modrinth: %q %v", n, err)
	}
	m.URL = "wanderwelt:wanderwelt-lodsync-26.2-0.2.0.jar"
	if n, err := ClientModDatei(m); err != nil || n != "wanderwelt-lodsync-26.2-0.2.0.jar" {
		t.Errorf("wanderwelt: %q %v", n, err)
	}
	m.URL = "WANDERWELT:x.jar"
	if n, err := ClientModDatei(m); err != nil || n != "x.jar" {
		t.Errorf("Schema groß: %q %v", n, err)
	}
}

func TestValidModFileName(t *testing.T) {
	for _, n := range []string{"a.jar", "sodium-fabric-0.9.2+mc26.2.jar", "x_wanderwelt.jar", "A-b_c.d+e.jar"} {
		if !ValidModFileName(n) {
			t.Errorf("%q abgelehnt", n)
		}
	}
	for _, n := range []string{"", ".jar", "a.jar.disabled", "a.JAR", "../a.jar", `a\b.jar`, "a/b.jar", "C:a.jar", "a b.jar", "ä.jar", ".hidden.jar", "a..jar",
		"a.jar\x00", strings.Repeat("a", 150) + ".jar", "con.exe", "a.jar:stream", "*.jar", "a?.jar"} {
		if ValidModFileName(n) {
			t.Errorf("%q angenommen", n)
		}
	}
}

func TestValidateClientMods(t *testing.T) {
	mk := func(id, mod string, abh ...string) ClientMod {
		m := gueltigerEintrag()
		m.ID, m.ModID, m.AbhaengigVon = id, mod, abh
		m.URL = "https://cdn.modrinth.com/data/a/versions/b/" + id + ".jar"
		return m
	}
	if err := ValidateClientMods(nil); err != nil {
		t.Errorf("leer: %v", err)
	}
	if err := ValidateClientMods([]ClientMod{mk("a", "amod"), mk("b", "bmod", "a"), mk("c", "cmod", "a", "b")}); err != nil {
		t.Errorf("gültig: %v", err)
	}
	bad := map[string][]ClientMod{
		"doppelte ID":        {mk("a", "amod"), mk("a", "bmod")},
		"doppelte Mod-ID":    {mk("a", "amod"), mk("b", "amod")},
		"Abhängigkeit fehlt": {mk("a", "amod", "x")},
		"Kreis 2":            {mk("a", "amod", "b"), mk("b", "bmod", "a")},
		"Kreis 3":            {mk("a", "amod", "b"), mk("b", "bmod", "c"), mk("c", "cmod", "a")},
		"ungültiger Eintrag": {mk("a", "amod"), {ID: "b"}},
	}
	for name, l := range bad {
		err := ValidateClientMods(l)
		if err == nil {
			t.Errorf("%s: angenommen", name)
		}
	}
	if err := ValidateClientMods([]ClientMod{mk("a", "amod"), {ID: "b"}}); err == nil || !strings.Contains(err.Error(), "client_mods[2]") {
		t.Errorf("Meldung ohne Nummer: %v", err)
	}
	var viele []ClientMod
	for i := range MaxClientMods + 1 {
		viele = append(viele, mk("m"+strings.Repeat("x", i%30)+string(rune('a'+i/30)), "mod"+strings.Repeat("x", i%30)+string(rune('a'+i/30))))
	}
	if err := ValidateClientMods(viele); err == nil || !strings.Contains(err.Error(), "höchstens") {
		t.Errorf("zu viele: %v", err)
	}
}
