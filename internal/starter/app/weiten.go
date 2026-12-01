package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/bench"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/mcserver"
)

// setzeWeitenFn stellt Sicht- und Simulationsweite des laufenden Servers um
// (im Test austauschbar).
var setzeWeitenFn = mcserver.SetzeWeiten

// weitenFrist: So lange darf die Umstellung der laufenden Welt dauern.
const weitenFrist = 15 * time.Second

// profilAntwort ist die Antwort der Aktion „profil“: das gespeicherte Profil
// wie bisher, dazu optional ein Text fürs Fenster (Hinweis zur Live-Änderung
// der Weiten; fehlt, wenn es nichts zu sagen gibt).
type profilAntwort struct {
	api.Profile
	Hinweis string `json:"hinweis,omitempty"`
}

// saveProfileLive speichert das Leistungsprofil p (wie saveProfile) und stellt
// danach, wenn dieser PC gerade hostet, der Server läuft und sich Sicht- oder
// Simulationsweite geändert haben, die laufende Welt sofort um. Das Profil ist
// in jedem Fall gespeichert; ein Fehler der Umstellung ist kein Fehler der
// Aktion, sondern der Hinweis (leer: nichts zu sagen).
func (a *App) saveProfileLive(ctx context.Context, p api.Profile) (hinweis string, err error) {
	old, err := a.speichereProfil(p)
	if err != nil {
		return "", err
	}
	if old.ViewDistance == p.ViewDistance && old.SimulationDistance == p.SimulationDistance {
		return "", nil
	}
	a.mu.Lock()
	srv := a.hostSrv
	hostet := a.hostCancel != nil
	a.mu.Unlock()
	if !hostet || srv == nil || !srv.laeuft.Load() {
		return "", nil // gilt beim nächsten Start
	}
	ctx, cancel := context.WithTimeout(ctx, weitenFrist)
	defer cancel()
	switch err := setzeWeitenFn(ctx, srv, p.ViewDistance, p.SimulationDistance); {
	case err == nil:
		log.Printf("Weiten live geändert: Sichtweite %d, Simulationsweite %d", p.ViewDistance, p.SimulationDistance)
		return fmt.Sprintf("Gilt sofort: Sichtweite %d, Simulationsweite %d.", p.ViewDistance, p.SimulationDistance), nil
	case errors.Is(err, mcserver.ErrWeitenModAlt):
		log.Printf("Weiten live: Server-Mod zu alt, gilt beim nächsten Start")
		return "Gespeichert. Die Server-Mod ist noch die alte – die neuen Weiten gelten nach dem nächsten Start des Servers.", nil
	default:
		log.Printf("Weiten live: %v", err)
		return "Gespeichert, aber die laufende Welt konnte nicht umgestellt werden: " + err.Error(), nil
	}
}

// weitenImSpiel: Jemand hat die Weiten des laufenden Servers geändert, nicht
// der Starter (ein Op im Spiel oder die Konsole); srv meldet es mit den Werten
// der Mod-Zeile im Server-Log. Hostet dieser PC mit srv und weichen die Werte
// vom gespeicherten Leistungsprofil ab, übernimmt das Profil sie, damit
// Profil und Server nicht auseinanderlaufen und die Werte beim nächsten Start
// gelten. Die Welt wird dabei nicht noch einmal umgestellt, der Server hat die
// Werte schon. Alles andere (kein Hosten, Werte außerhalb der Grenzen, Profil
// nicht les- oder speicherbar) bleibt ohne Folge, ein Fehler steht im Log.
func (a *App) weitenImSpiel(srv *watchedServer, sicht, simulation int) {
	a.mu.Lock()
	hostet := a.hostCancel != nil && srv != nil && a.hostSrv == srv && srv.laeuft.Load()
	a.mu.Unlock()
	if !hostet {
		return
	}
	if sicht < mcserver.MinWeite || sicht > mcserver.MaxWeite || simulation < mcserver.MinWeite || simulation > mcserver.MaxWeite {
		log.Printf("Weiten im Spiel: Sicht %d, Simulation %d liegen nicht in %d–%d, ignoriert",
			sicht, simulation, mcserver.MinWeite, mcserver.MaxWeite)
		return
	}
	p, err := bench.LoadProfile()
	if err != nil {
		log.Printf("Weiten im Spiel: Leistungsprofil nicht lesbar, nicht übernommen: %v", err)
		return
	}
	if p.ViewDistance == sicht && p.SimulationDistance == simulation {
		return
	}
	p.ViewDistance, p.SimulationDistance = sicht, simulation
	if _, err := a.speichereProfil(p); err != nil {
		log.Printf("Weiten im Spiel: Leistungsprofil nicht gespeichert: %v", err)
		return
	}
	log.Printf("Weiten im Spiel geändert: Sicht %d, Simulation %d – ins Profil übernommen.", sicht, simulation)
}
