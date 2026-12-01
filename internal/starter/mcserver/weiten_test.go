package mcserver

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func TestSetzeWeitenSchicktBefehlUndPrueftAntwort(t *testing.T) {
	srv := newFakeRCON(t, func(cmd string) string {
		if cmd == "wanderwelt weiten 12 10" {
			return "Sichtweite 12, Simulationsweite 10\n"
		}
		return "Unknown or incomplete command, see below for error"
	})
	if err := SetzeWeiten(t.Context(), srv.fabric(), 12, 10); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.cmds) != 1 || srv.cmds[0] != "wanderwelt weiten 12 10" {
		t.Fatalf("Befehle beim Server: %q", srv.cmds)
	}
}

func TestSetzeWeitenFehler(t *testing.T) {
	tests := []struct {
		name         string
		antwort      string
		sicht, simul int
		wantAlt      bool
		wantText     string
	}{
		{"ältere Mod", "Unknown or incomplete command, see below for error\nwanderwelt weiten 8 8<--[HERE]", 8, 8, true, "Server-Mod kann das noch nicht"},
		{"andere Werte", "Sichtweite 8, Simulationsweite 6", 8, 8, false, "Simulationsweite 6 statt 8"},
		{"andere Sicht", "Sichtweite 7, Simulationsweite 8", 8, 8, false, "Sichtweite 7 statt 8"},
		{"Unsinn", "Done", 8, 8, false, "Unerwartete Antwort"},
		{"leer", "", 8, 8, false, "Unerwartete Antwort"},
		{"Zusatztext", "Sichtweite 8, Simulationsweite 8 und mehr", 8, 8, false, "Unerwartete Antwort"},
		{"Argumentfehler", "Expected integer at position 16: wanderwelt weiten <--[HERE]", 8, 8, false, "Unerwartete Antwort"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newFakeRCON(t, func(string) string { return tt.antwort })
			err := SetzeWeiten(t.Context(), srv.fabric(), tt.sicht, tt.simul)
			if err == nil {
				t.Fatal("kein Fehler")
			}
			if errors.Is(err, ErrWeitenModAlt) != tt.wantAlt {
				t.Fatalf("ErrWeitenModAlt = %v, Fehler: %v", !tt.wantAlt, err)
			}
			if !strings.Contains(err.Error(), tt.wantText) {
				t.Fatalf("Fehlertext %q enthält nicht %q", err, tt.wantText)
			}
		})
	}
}

func TestSetzeWeitenPruftGrenzenVorDemSenden(t *testing.T) {
	srv := newFakeRCON(t, func(string) string { return "Sichtweite 8, Simulationsweite 8" })
	f := srv.fabric()
	for _, w := range [][2]int{{MinWeite - 1, 8}, {8, MinWeite - 1}, {MaxWeite + 1, 8}, {8, MaxWeite + 1}, {0, 0}, {-1, 8}} {
		if err := SetzeWeiten(t.Context(), f, w[0], w[1]); err == nil {
			t.Fatalf("%v angenommen", w)
		}
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.cmds) != 0 {
		t.Fatalf("ungültige Werte wurden gesendet: %q", srv.cmds)
	}
}

func TestSetzeWeitenGrenzwerteGehen(t *testing.T) {
	for _, w := range [][2]int{{MinWeite, MaxWeite}, {MaxWeite, MinWeite}} {
		srv := newFakeRCON(t, func(cmd string) string {
			var s, m int
			if _, err := fmt.Sscanf(cmd, "wanderwelt weiten %d %d", &s, &m); err != nil {
				return "?"
			}
			return "Sichtweite " + strconv.Itoa(s) + ", Simulationsweite " + strconv.Itoa(m)
		})
		if err := SetzeWeiten(t.Context(), srv.fabric(), w[0], w[1]); err != nil {
			t.Fatalf("%v: %v", w, err)
		}
	}
}

func TestSetzeWeitenServerLaeuftNicht(t *testing.T) {
	err := SetzeWeiten(t.Context(), &fabric{}, 8, 8)
	if err == nil || !strings.Contains(err.Error(), "Server läuft nicht") {
		t.Fatalf("Fehler: %v", err)
	}
	if errors.Is(err, ErrWeitenModAlt) {
		t.Fatal("falsche Meldung: Mod zu alt")
	}
}

func TestSetzeWeitenRconFehler(t *testing.T) {
	srv := newFakeRCON(t, func(string) string { return "" })
	f := srv.fabric()
	f.rc.password = "falsch"
	err := SetzeWeiten(t.Context(), f, 8, 8)
	if err == nil || !strings.Contains(err.Error(), "nicht geändert") {
		t.Fatalf("Fehler: %v", err)
	}
}
