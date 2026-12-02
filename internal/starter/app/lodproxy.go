package app

import (
	"log"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/lodproxy"
)

// startLodProxy startet den lokalen Weiterleiter für die lodsync-Mod
// (127.0.0.1, siehe Paket lodproxy). Port und Geheimnis stehen in
// lodsync-starter.json im Datenverzeichnis. Scheitert der Start, läuft der
// Starter ohne (die Mod tut dann nichts). Der Aufrufer ruft das Ergebnis beim
// Beenden; es löscht die Datei wieder.
func (a *App) startLodProxy() (stop func()) {
	q := &lodproxy.Gruppenquelle{
		Name: func(id string) string {
			a.mu.Lock()
			defer a.mu.Unlock()
			return a.titel[id]
		},
	}
	d, err := lodproxy.Starten(lodproxy.DienstOptionen{Aufloeser: q})
	if err != nil {
		log.Printf("LOD-Weiterleiter nicht gestartet: %v", err)
		return func() {}
	}
	return d.Beenden
}
