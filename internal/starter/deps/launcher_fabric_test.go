package deps

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// profilTestOrdner legt einen .minecraft-Ordner mit launcher_profiles.json
// (ein fremdes Profil des Nutzers) an und setzt WANDERWELT_MINECRAFT_DIR.
func profilTestOrdner(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("WANDERWELT_MINECRAFT_DIR", dir)
	const roh = `{"profiles":{"eigenes":{"name":"Mein Profil","lastVersionId":"1.21.4","type":"custom","javaArgs":"-Xmx4G"}},"settings":{"x":1},"version":3}`
	if err := os.WriteFile(filepath.Join(dir, "launcher_profiles.json"), []byte(roh), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func legeFabricVersion(t *testing.T, dir, id string) {
	t.Helper()
	p := filepath.Join(dir, "versions", id, id+".json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"id":"`+id+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

// profilStand liest wanderwelt und das fremde Profil aus der Datei.
func profilStand(t *testing.T, dir string) (wanderwelt, eigenes map[string]any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "launcher_profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Profiles map[string]map[string]any `json:"profiles"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Profiles["wanderwelt"], doc.Profiles["eigenes"]
}

func setzeWanderwelt(t *testing.T, dir, version string) {
	t.Helper()
	p := filepath.Join(dir, "launcher_profiles.json")
	data, _ := os.ReadFile(p)
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	doc["profiles"].(map[string]any)["wanderwelt"] = map[string]any{"name": "wanderwelt", "type": "custom", "lastVersionId": version}
	data, _ = json.Marshal(doc)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Ohne Fabric entsteht das Profil wie bisher mit der Vanilla-Version; ein
// fremdes Profil bleibt unverändert.
func TestEnsureLauncherProfileVanilla(t *testing.T) {
	dir := profilTestOrdner(t)
	if err := EnsureLauncherProfile("26.2"); err != nil {
		t.Fatal(err)
	}
	w, e := profilStand(t, dir)
	if w["lastVersionId"] != "26.2" || w["name"] != "wanderwelt" || w["type"] != "custom" {
		t.Errorf("wanderwelt: %v", w)
	}
	if e["lastVersionId"] != "1.21.4" || e["javaArgs"] != "-Xmx4G" || e["name"] != "Mein Profil" {
		t.Errorf("fremdes Profil verändert: %v", e)
	}
}

// Mit Fabric für diese Version startet das Profil Fabric; Fabric anderer
// Minecraft-Versionen zählt nicht; ein anderes Profil des Nutzers bleibt
// unangetastet.
func TestEnsureLauncherProfileMitFabric(t *testing.T) {
	dir := profilTestOrdner(t)
	legeFabricVersion(t, dir, "fabric-loader-0.19.0-1.21.4") // andere Minecraft-Version
	if err := EnsureLauncherProfile("26.2"); err != nil {
		t.Fatal(err)
	}
	if w, _ := profilStand(t, dir); w["lastVersionId"] != "26.2" {
		t.Fatalf("Fabric einer anderen Version beachtet: %v", w)
	}
	// Fabric wird nachinstalliert: das Profil wird umgestellt.
	legeFabricVersion(t, dir, "fabric-loader-0.20.1-26.2")
	if err := EnsureLauncherProfile("26.2"); err != nil {
		t.Fatal(err)
	}
	w, e := profilStand(t, dir)
	if w["lastVersionId"] != "fabric-loader-0.20.1-26.2" {
		t.Errorf("nicht umgestellt: %v", w)
	}
	if e["lastVersionId"] != "1.21.4" || e["javaArgs"] != "-Xmx4G" || e["name"] != "Mein Profil" {
		t.Errorf("fremdes Profil verändert: %v", e)
	}
}

// Das Profil bleibt bei der eingestellten, vorhandenen Fabric-Version; ist
// sie nicht (mehr) da oder passt die Minecraft-Version nicht, gilt die
// neueste; mit mehreren Loadern zählt die Versionsnummer, nicht die
// Schreibweise (0.9.0 < 0.10.0).
func TestEnsureLauncherProfileWaehltFabricVersion(t *testing.T) {
	dir := profilTestOrdner(t)
	legeFabricVersion(t, dir, "fabric-loader-0.9.0-26.2")
	legeFabricVersion(t, dir, "fabric-loader-0.10.0-26.2")
	erwartet := func(was, want string) {
		t.Helper()
		if err := EnsureLauncherProfile("26.2"); err != nil {
			t.Fatal(err)
		}
		if w, _ := profilStand(t, dir); w["lastVersionId"] != want {
			t.Fatalf("%s: %v, erwartet %s", was, w, want)
		}
	}
	erwartet("neueste", "fabric-loader-0.10.0-26.2")
	// Der Nutzer hat 0.9.0 gewählt: das bleibt.
	setzeWanderwelt(t, dir, "fabric-loader-0.9.0-26.2")
	erwartet("eingestellte Version", "fabric-loader-0.9.0-26.2")
	// Eingestellte Fabric-Version existiert nicht (mehr): neueste.
	setzeWanderwelt(t, dir, "fabric-loader-0.8.0-26.2")
	erwartet("fehlende Version", "fabric-loader-0.10.0-26.2")
	// Fabric einer anderen Minecraft-Version eingestellt: für 26.2 die neueste.
	legeFabricVersion(t, dir, "fabric-loader-0.19.0-1.21.4")
	setzeWanderwelt(t, dir, "fabric-loader-0.19.0-1.21.4")
	erwartet("andere Minecraft-Version", "fabric-loader-0.10.0-26.2")
	// Ein Ordner ohne JSON zählt nicht.
	if err := os.MkdirAll(filepath.Join(dir, "versions", "fabric-loader-0.30.0-26.2"), 0o755); err != nil {
		t.Fatal(err)
	}
	erwartet("Ordner ohne JSON", "fabric-loader-0.10.0-26.2")
}

// Eine Versions-ID mit Pfadanteilen im Profil wird nicht als Fabric
// übernommen.
func TestEnsureLauncherProfileFremdeIDBleibtNichtStehen(t *testing.T) {
	dir := profilTestOrdner(t)
	setzeWanderwelt(t, dir, `..\..\evil`)
	if err := EnsureLauncherProfile("26.2"); err != nil {
		t.Fatal(err)
	}
	if w, _ := profilStand(t, dir); w["lastVersionId"] != "26.2" {
		t.Fatalf("%v", w)
	}
}
