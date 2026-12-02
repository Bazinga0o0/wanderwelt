package app

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// „Zuletzt gesehene Version“ der Neuigkeiten: je PC in einstellungen.json,
// nur nach vorn, ohne die anderen Einstellungen anzufassen.
func TestNeuigkeitenGesehenLesenSpeichern(t *testing.T) {
	t.Setenv("WANDERWELT_HOME", t.TempDir())
	if got := neuigkeitenGesehen(); got != "" {
		t.Fatalf("ohne Datei: %q", got)
	}
	if err := setLauncherOeffnen(false); err != nil {
		t.Fatal(err)
	}
	if err := setNeuigkeitenGesehen("0.1.9"); err != nil {
		t.Fatal(err)
	}
	if got := neuigkeitenGesehen(); got != "0.1.9" {
		t.Fatalf("gesehen %q", got)
	}
	if launcherOeffnenAn() {
		t.Error("Die Launcher-Einstellung ging beim Speichern verloren")
	}
	// Nur nach vorn: 0.1.10 ist neuer als 0.1.9 (nicht als Text verglichen).
	for _, c := range []struct{ setze, want string }{
		{"0.1.10", "0.1.10"},
		{"0.1.9", "0.1.10"},
		{"0.1.10", "0.1.10"},
		{"0.2.0", "0.2.0"},
	} {
		if err := setNeuigkeitenGesehen(c.setze); err != nil {
			t.Fatal(err)
		}
		if got := neuigkeitenGesehen(); got != c.want {
			t.Errorf("nach %q: %q, want %q", c.setze, got, c.want)
		}
	}
	// Nichts, was keine Version ist.
	for _, schlecht := range []string{"", "dev", "5963b1b", "1.2", "v1.2.3", "1.2.3 ", "<b>"} {
		if err := setNeuigkeitenGesehen(schlecht); err == nil {
			t.Errorf("%q wurde angenommen", schlecht)
		}
	}
	if got := neuigkeitenGesehen(); got != "0.2.0" {
		t.Errorf("schlechte Werte haben etwas geändert: %q", got)
	}
}

func TestNeuigkeitenGesehenVerdorbeneDatei(t *testing.T) {
	t.Setenv("WANDERWELT_HOME", t.TempDir())
	if err := os.WriteFile(pcPfad(), []byte("{kaputt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := neuigkeitenGesehen(); got != "" {
		t.Fatalf("verdorbene Datei: %q", got)
	}
	if err := setNeuigkeitenGesehen("0.1.11"); err != nil {
		t.Fatal(err)
	}
	if got := neuigkeitenGesehen(); got != "0.1.11" {
		t.Fatalf("nach dem Ersetzen: %q", got)
	}
}

// Das Fenster meldet die Version über POST /v1/neuigkeiten und liest sie aus
// dem Zustand zurück.
func TestFensterNeuigkeitenGesehen(t *testing.T) {
	probeAnzeige(t)
	ft := startFenster(t, nil)
	holeZustand := func() fensterapi.Zustand {
		t.Helper()
		code, body := ft.mit(t, "GET", "/v1/zustand", "")
		if code != http.StatusOK {
			t.Fatalf("zustand: %d %q", code, body)
		}
		var z fensterapi.Zustand
		if err := json.Unmarshal([]byte(body), &z); err != nil {
			t.Fatal(err)
		}
		return z
	}
	if z := holeZustand(); z.NeuigkeitenGesehen != "" {
		t.Fatalf("Standard: %q", z.NeuigkeitenGesehen)
	}
	if code, body := ft.mit(t, "POST", "/v1/neuigkeiten", `{"version":"0.1.11"}`); code != http.StatusOK || !strings.Contains(body, `"gesehen":"0.1.11"`) {
		t.Fatalf("neuigkeiten: %d %q", code, body)
	}
	if z := holeZustand(); z.NeuigkeitenGesehen != "0.1.11" {
		t.Fatalf("Zustand nach dem Melden: %q", z.NeuigkeitenGesehen)
	}
	if code, _ := ft.mit(t, "POST", "/v1/neuigkeiten", `{"version":"0.1.2"}`); code != http.StatusOK {
		t.Fatalf("ältere Version: %d", code)
	}
	if got := neuigkeitenGesehen(); got != "0.1.11" {
		t.Errorf("ältere Version hat den Stand zurückgesetzt: %q", got)
	}
	for _, body := range []string{`kaputt`, `{"version":"quatsch"}`, `{}`} {
		if code, _ := ft.mit(t, "POST", "/v1/neuigkeiten", body); code != http.StatusBadRequest {
			t.Errorf("Körper %q: %d, erwartet 400", body, code)
		}
	}
	if code, _, _ := ft.roh(t, "POST", "/v1/neuigkeiten", ft.host, "", `{"version":"9.9.9"}`); code != http.StatusForbidden {
		t.Fatalf("ohne Token: %d, erwartet 403", code)
	}
	if got := neuigkeitenGesehen(); got != "0.1.11" {
		t.Errorf("Anfrage ohne Token hat den Stand geändert: %q", got)
	}
}
