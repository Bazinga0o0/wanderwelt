package mcserver

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Grenzen für Sicht- und Simulationsweite, wie im Leistungsprofil
// (internal/starter/bench), auch die Server-Mod erlaubt 3–32.
const (
	MinWeite = 3
	MaxWeite = 32
)

// ErrWeitenModAlt heißt: Die Server-Mod (wanderwelt-chatverlauf) kennt den
// Befehl "wanderwelt weiten" noch nicht, weil auf dem laufenden Server noch
// eine ältere Fassung geladen ist.
var ErrWeitenModAlt = errors.New("Die Server-Mod kann das noch nicht – nach dem nächsten Update (Neustart des Servers)")

// Antwort der Mod: "Sichtweite 12, Simulationsweite 10".
var weitenAntwortRe = regexp.MustCompile(`^Sichtweite (\d+), Simulationsweite (\d+)$`)

// respUnbekannterBefehl beginnt die Antwort des Servers auf einen Befehl, den
// er nicht kennt (oder nicht vollständig versteht).
const respUnbekannterBefehl = "Unknown or incomplete command"

// SetzeWeiten ändert Sicht- und Simulationsweite des laufenden Servers sofort,
// ohne Neustart: Der Befehl "wanderwelt weiten <sicht> <simulation>" der
// Server-Mod läuft über die RCON-Verbindung von srv. Die Antwort der Mod muss
// genau die gewünschten Werte nennen, sonst ist es ein Fehler. server.properties
// bleibt unberührt; beim nächsten Start gilt wieder das Leistungsprofil.
//
// Fehler sind lesbarer deutscher Text: Werte außerhalb von MinWeite–MaxWeite,
// Server läuft nicht, Mod zu alt (ErrWeitenModAlt, mit errors.Is prüfbar),
// unerwartete Antwort.
func SetzeWeiten(ctx context.Context, srv Server, sicht, simulation int) error {
	if sicht < MinWeite || sicht > MaxWeite {
		return fmt.Errorf("Sichtweite %d liegt nicht in %d–%d", sicht, MinWeite, MaxWeite)
	}
	if simulation < MinWeite || simulation > MaxWeite {
		return fmt.Errorf("Simulationsweite %d liegt nicht in %d–%d", simulation, MinWeite, MaxWeite)
	}
	resp, err := srv.Command(ctx, "wanderwelt weiten "+strconv.Itoa(sicht)+" "+strconv.Itoa(simulation))
	if err != nil {
		if strings.Contains(err.Error(), "Server läuft nicht") {
			return errors.New("Der Server läuft nicht, die Weiten lassen sich nicht ändern")
		}
		return fmt.Errorf("Die Weiten konnten nicht geändert werden: %w", err)
	}
	resp = strings.TrimSpace(resp)
	if strings.HasPrefix(resp, respUnbekannterBefehl) {
		return ErrWeitenModAlt
	}
	m := weitenAntwortRe.FindStringSubmatch(resp)
	if m == nil {
		return fmt.Errorf("Unerwartete Antwort des Servers auf die Weiten-Änderung: %q", resp)
	}
	gotSicht, _ := strconv.Atoi(m[1])
	gotSim, _ := strconv.Atoi(m[2])
	if gotSicht != sicht || gotSim != simulation {
		return fmt.Errorf("Der Server hat andere Weiten gesetzt als gewünscht (Sichtweite %d statt %d, Simulationsweite %d statt %d)",
			gotSicht, sicht, gotSim, simulation)
	}
	return nil
}
