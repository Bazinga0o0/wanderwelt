package server_test

// Sofort-Hinweis auf eine neue Starter-Version: Der Status trägt Version und
// SHA-256 des Manifest-Eintrags starter (api.StarterHinweis), sonst nichts.

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/server"
)

// statusRoh holt GET /v1/status als rohe Bytes (wie ein Starter, der es
// selbst dekodiert).
func statusRoh(t *testing.T, e *manifestEnv) []byte {
	t.Helper()
	code, body := rohGET(t, e.base, userA, "/v1/status")
	if code != http.StatusOK {
		t.Fatalf("GET /v1/status: %d %s", code, body)
	}
	return body
}

// Das Feld steht nur im Status, wenn das ausgelieferte Manifest einen starter
// nennt; es trägt genau Version und SHA-256 (keine URL, keine Größe, keine
// Namen), folgt dem Neuladen und fällt mit einem nicht auslieferbaren
// starter weg.
func TestStatusStarterHinweis(t *testing.T) {
	captureLog(t)
	exe := []byte("MZ wanderwelt 0.5.0")
	sum := hexSHA256(exe)
	e := newManifestEnv(t, starterManifest("26.2", ""))
	if err := e.srv.ReloadManifest(); err != nil { // wie beim Start
		t.Fatal(err)
	}
	if st := getStatus(t, e.base, userA); st.Starter != nil {
		t.Fatalf("Hinweis ohne starter im Manifest: %+v", st.Starter)
	}
	if b := statusRoh(t, e); strings.Contains(string(b), `"starter"`) {
		t.Fatalf("Feld starter ohne Eintrag im JSON:\n%s", b)
	}

	writeFile(t, filepath.Join(server.ArtifactDir(e.dir), "wanderwelt-0.5.0.exe"), exe)
	writeFile(t, e.manifest, []byte(starterManifest("26.2",
		starterEntry("0.5.0", "wanderwelt:wanderwelt-0.5.0.exe", sum, int64(len(exe))))))
	if st := getStatus(t, e.base, userA); st.Starter != nil {
		t.Fatalf("Hinweis vor dem Neuladen: %+v", st.Starter)
	}
	if err := e.srv.ReloadManifest(); err != nil {
		t.Fatal(err)
	}
	st := getStatus(t, e.base, userA)
	if st.Starter == nil || *st.Starter != (api.StarterHinweis{Version: "0.5.0", SHA256: sum}) {
		t.Fatalf("Hinweis: %+v", st.Starter)
	}
	// Nur diese zwei Felder, nichts Geheimes (Ab fehlt ohne Eintrag).
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(statusRoh(t, e), &raw); err != nil {
		t.Fatal(err)
	}
	var felder map[string]any
	if err := json.Unmarshal(raw["starter"], &felder); err != nil {
		t.Fatal(err)
	}
	if len(felder) != 2 || felder["version"] != "0.5.0" || felder["sha256"] != sum {
		t.Fatalf("Felder im Hinweis: %v", felder)
	}
	if f := fremdeAdressen(statusRoh(t, e), emailA); len(f) > 0 {
		t.Fatalf("Adresse im Status: %v", f)
	}

	// Datei verschwindet, Neuladen: kein auslieferbarer starter, kein Hinweis.
	writeFile(t, e.manifest, []byte(starterManifest("26.2",
		starterEntry("0.6.0", "wanderwelt:wanderwelt-0.6.0.exe", hexSHA256([]byte("0.6.0")), 0))))
	if err := e.srv.ReloadManifest(); err != nil {
		t.Fatal(err)
	}
	if st := getStatus(t, e.base, userA); st.Starter != nil {
		t.Fatalf("Hinweis auf nicht auslieferbaren starter: %+v", st.Starter)
	}
}

// ab im Manifest (optional) steht im Hinweis und im Manifest selbst.
func TestStatusStarterHinweisAb(t *testing.T) {
	captureLog(t)
	exe := []byte("MZ wanderwelt 0.5.0")
	sum := hexSHA256(exe)
	e := newManifestEnv(t, starterManifest("26.2", starterEntry("0.5.0", "wanderwelt:wanderwelt-0.5.0.exe", sum, 0)+
		"  ab: 2026-12-02T02:00:00+01:00\n"))
	writeFile(t, filepath.Join(server.ArtifactDir(e.dir), "wanderwelt-0.5.0.exe"), exe)
	if err := e.srv.ReloadManifest(); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)
	st := getStatus(t, e.base, userA)
	if st.Starter == nil || !st.Starter.Ab.Equal(want) {
		t.Fatalf("Hinweis: %+v", st.Starter)
	}
	if m := e.get(t); m.Starter == nil || !m.Starter.Ab.Equal(want) {
		t.Fatalf("Manifest: %+v", m.Starter)
	}
}

// Ein älterer Starter kennt das Feld nicht und liest die Antwort nicht
// strikt: Seine Struktur ohne das Feld dekodiert die neue Antwort wie die
// alte, und die Felder, die er kennt, stimmen.
func TestStatusStarterHinweisAelterStarter(t *testing.T) {
	captureLog(t)
	exe := []byte("MZ wanderwelt 0.5.0")
	e := newManifestEnv(t, starterManifest("26.2",
		starterEntry("0.5.0", "wanderwelt:wanderwelt-0.5.0.exe", hexSHA256(exe), 0)))
	writeFile(t, filepath.Join(server.ArtifactDir(e.dir), "wanderwelt-0.5.0.exe"), exe)
	if err := e.srv.ReloadManifest(); err != nil {
		t.Fatal(err)
	}
	body := statusRoh(t, e)
	if !strings.Contains(string(body), `"starter":{"version":"0.5.0"`) {
		t.Fatalf("neue Antwort ohne Hinweis:\n%s", body)
	}
	// So dekodiert ein Starter vor dem Feld (client.Status: json.Unmarshal in
	// eine Struktur ohne starter).
	var alt struct {
		Host           *api.HostInfo    `json:"host,omitempty"`
		HostReady      bool             `json:"host_ready"`
		Players        []string         `json:"players"`
		HeadGeneration int64            `json:"head_generation"`
		WorldID        string           `json:"world_id"`
		Maintenance    *api.Maintenance `json:"maintenance,omitempty"`
		Members        int              `json:"members,omitempty"`
	}
	if err := json.Unmarshal(body, &alt); err != nil {
		t.Fatalf("älterer Starter liest die Antwort nicht: %v", err)
	}
	if alt.Members != 1 || alt.Players == nil {
		t.Fatalf("bekannte Felder fehlen: %+v", alt)
	}
}
