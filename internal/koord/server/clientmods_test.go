package server_test

import (
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/server"
)

func hexSHA512(b []byte) string {
	h := sha512.Sum512(b)
	return hex.EncodeToString(h[:])
}

func clientModsManifest(entries ...string) string {
	return starterManifest("26.2", "client_mods:\n"+strings.Join(entries, ""))
}

// cmEintrag ist ein Eintrag mit URL wanderwelt:<datei>.
func cmEintrag(id, modID, datei, sha string, size int64) string {
	s := fmt.Sprintf("  - id: %s\n    name: %s\n    kategorie: wanderwelt\n    mc_version: \"26.2\"\n    version: \"1\"\n    url: \"wanderwelt:%s\"\n    sha512: \"%s\"\n    mod_id: %s\n",
		id, id, datei, sha, modID)
	if size != 0 {
		s += fmt.Sprintf("    size: %d\n", size)
	}
	return s
}

func cmModrinth(id, modID string) string {
	return fmt.Sprintf("  - id: %s\n    name: %s\n    kategorie: kern\n    mc_version: \"26.2\"\n    version: \"1\"\n    url: \"https://cdn.modrinth.com/data/a/versions/b/%s.jar\"\n    sha512: \"%s\"\n    size: 1000\n    mod_id: %s\n",
		id, id, id, strings.Repeat("ab", 64), modID)
}

// Einträge mit wanderwelt:<datei> liefert der Koordinator nur aus, wenn die
// Datei im Artefakt-Ordner liegt und Hash (und Größe) stimmen – sonst fehlt
// der Eintrag im ausgelieferten Katalog (Fehler im Log); https-Einträge
// bleiben unberührt, der Rest des Manifests auch.
func TestManifestClientModsChecked(t *testing.T) {
	jar := []byte("PK lodsync jar")
	sum := hexSHA512(jar)
	for _, tc := range []struct {
		name    string
		entry   string
		put     bool
		wantErr string
	}{
		{"passt", cmEintrag("lodsync", "wanderwelt-lodsync", "lod.jar", sum, int64(len(jar))), true, ""},
		{"passt ohne size", cmEintrag("lodsync", "wanderwelt-lodsync", "lod.jar", strings.ToUpper(sum), 0), true, ""},
		{"Datei fehlt", cmEintrag("lodsync", "wanderwelt-lodsync", "lod.jar", sum, 0), false, "lod.jar"},
		{"Hash falsch", cmEintrag("lodsync", "wanderwelt-lodsync", "lod.jar", hexSHA512([]byte("anders")), 0), true, "im Manifest steht sha512"},
		{"Größe falsch", cmEintrag("lodsync", "wanderwelt-lodsync", "lod.jar", sum, int64(len(jar))+1), true, "im Manifest steht size"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLog(t)
			e := newManifestEnv(t, clientModsManifest(cmModrinth("sodium", "sodium"), tc.entry))
			if tc.put {
				writeFile(t, filepath.Join(server.ArtifactDir(e.dir), "lod.jar"), jar)
			}
			if err := e.srv.ReloadManifest(); err != nil {
				t.Fatal(err)
			}
			m := e.get(t)
			ids := func(l []api.ClientMod) (out []string) {
				for _, c := range l {
					out = append(out, c.ID)
				}
				return
			}
			if m.MinecraftVersion != "26.2" {
				t.Fatalf("minecraft_version %q", m.MinecraftVersion)
			}
			if tc.wantErr == "" {
				if got := ids(m.ClientMods); len(got) != 2 {
					t.Fatalf("Katalog: %v\n%s", got, logs)
				}
				if strings.Contains(logs.String(), "CLIENT-MOD NICHT AUSLIEFERBAR") {
					t.Fatalf("Fehler im Log, obwohl alles passt:\n%s", logs)
				}
				return
			}
			if got := ids(m.ClientMods); len(got) != 1 || got[0] != "sodium" {
				t.Fatalf("Katalog: %v (nur sodium erwartet)", got)
			}
			l := logs.String()
			if !strings.Contains(l, "level=ERROR") || !strings.Contains(l, "CLIENT-MOD NICHT AUSLIEFERBAR") || !strings.Contains(l, tc.wantErr) {
				t.Fatalf("Log ohne Fehler zu %q:\n%s", tc.wantErr, l)
			}
		})
	}
}

// Ein ungültiger Abschnitt lässt das Neuladen scheitern; das bisherige
// Manifest samt Katalog gilt weiter.
func TestManifestClientModsUngueltigBeimNeuladen(t *testing.T) {
	logs := captureLog(t)
	e := newManifestEnv(t, clientModsManifest(cmModrinth("sodium", "sodium")))
	if m := e.get(t); len(m.ClientMods) != 1 {
		t.Fatalf("Start: %+v", m.ClientMods)
	}
	for name, bad := range map[string]string{
		"unbekanntes Feld": clientModsManifest(cmModrinth("sodium", "sodium") + "    neu: 1\n"),
		"fremder Host":     clientModsManifest(strings.Replace(cmModrinth("sodium", "sodium"), "cdn.modrinth.com", "example.org", 1)),
		"Hash fehlt":       clientModsManifest(strings.Replace(cmModrinth("sodium", "sodium"), "    sha512: \""+strings.Repeat("ab", 64)+"\"\n", "", 1)),
	} {
		writeFile(t, e.manifest, []byte(bad))
		if err := e.srv.ReloadManifest(); err == nil {
			t.Fatalf("%s: kein Fehler", name)
		}
		if m := e.get(t); len(m.ClientMods) != 1 || m.ClientMods[0].ID != "sodium" {
			t.Fatalf("%s: Katalog geändert: %+v", name, m.ClientMods)
		}
	}
	if !strings.Contains(logs.String(), "VERSIONS-MANIFEST NICHT NEU GELADEN") {
		t.Fatalf("kein Fehler im Log:\n%s", logs)
	}
	// Gültig nachgeliefert: gilt.
	writeFile(t, e.manifest, []byte(clientModsManifest(cmModrinth("sodium", "sodium"), cmModrinth("iris", "iris"))))
	if err := e.srv.ReloadManifest(); err != nil {
		t.Fatal(err)
	}
	if m := e.get(t); len(m.ClientMods) != 2 {
		t.Fatalf("nach dem Neuladen: %+v", m.ClientMods)
	}
}

// Ohne Abschnitt liefert das Manifest kein client_mods (ältere Starter
// ignorieren das Feld ohnehin; neue benutzen ihren eingebauten Katalog).
func TestManifestOhneClientMods(t *testing.T) {
	e := newManifestEnv(t, starterManifest("26.2", ""))
	if m := e.get(t); len(m.ClientMods) != 0 {
		t.Fatalf("%+v", m.ClientMods)
	}
}
