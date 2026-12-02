package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Eine Antwort eines älteren Koordinators (ohne starter) liest der neue
// Starter ohne Hinweis; die neue Antwort trägt das Feld klein und ohne Ab,
// solange Ab fehlt.
func TestStatusStarterHinweisJSON(t *testing.T) {
	var alt Status
	if err := json.Unmarshal([]byte(`{"host_ready":false,"players":[],"head_generation":3,"world_id":"w","minecraft_address":"x"}`), &alt); err != nil {
		t.Fatal(err)
	}
	if alt.Starter != nil {
		t.Fatalf("Hinweis aus einer alten Antwort: %+v", alt.Starter)
	}

	b, err := json.Marshal(Status{Starter: &StarterHinweis{Version: "0.5.0", SHA256: strings.Repeat("ab", 32)}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"starter":{"version":"0.5.0","sha256":"`+strings.Repeat("ab", 32)+`"}`) {
		t.Fatalf("JSON: %s", b)
	}
	b, _ = json.Marshal(Status{})
	if strings.Contains(string(b), "starter") {
		t.Fatalf("leeres Feld im JSON: %s", b)
	}
	b, _ = json.Marshal(StarterHinweis{Version: "0.5.0", SHA256: "x", Ab: time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)})
	if !strings.Contains(string(b), `"ab":"2026-12-02T01:00:00Z"`) {
		t.Fatalf("Ab: %s", b)
	}
	var h StarterHinweis
	if err := json.Unmarshal([]byte(`{"version":"0.5.0","sha256":"sha256:`+strings.Repeat("AB", 32)+`","unbekannt":1}`), &h); err != nil {
		t.Fatal(err)
	}
	if sum, ok := h.StarterSHA256(); !ok || sum != strings.Repeat("ab", 32) {
		t.Fatalf("StarterSHA256: %q %v", sum, ok)
	}
}
