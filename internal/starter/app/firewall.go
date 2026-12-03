package app

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/winsys"
)

// firewallAbgelehntDatei hält (RFC 3339), wann der Nutzer die UAC-Abfrage für
// die Firewall-Regel abgelehnt hat. Die Regel gilt für den ganzen PC, die
// Datei liegt deshalb in Home() und nicht im Ordner einer Gruppe.
const firewallAbgelehntDatei = "firewall-abgelehnt"

// firewallPruefenFn ist der Aufruf aus startHost (in Tests ausgeschaltet: Er
// würde unter Windows eine echte UAC-Abfrage öffnen).
var firewallPruefenFn = firewallPruefen

// firewallKernFn ist die eigentliche Prüfung samt UAC-Abfrage (in Tests
// ersetzbar, damit der Schutz in firewallPruefen ohne UAC prüfbar ist).
var firewallKernFn = firewallKern

// firewallLaeuft: Eine UAC-Abfrage läuft gerade. Startet der Nutzer das
// Hosten zweimal kurz nacheinander (z. B. Neustart des Servers), darf kein
// zweiter Dialog aufgehen.
var firewallLaeuft atomic.Bool

func firewallAbgelehntPfad() string {
	return filepath.Join(group.Home(), firewallAbgelehntDatei)
}

// firewallAbgelehnt liest den Zeitpunkt der letzten Ablehnung; fehlt die
// Datei oder ist sie unlesbar, gilt „nie abgelehnt“ (Nullzeit).
func firewallAbgelehnt() time.Time {
	b, err := os.ReadFile(firewallAbgelehntPfad())
	if err != nil {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	if err != nil {
		return time.Time{}
	}
	return t
}

func firewallAbgelehntSpeichern(t time.Time) {
	if err := os.MkdirAll(group.Home(), 0o755); err != nil {
		log.Printf("Firewall: Ablehnung nicht gespeichert: %v", err)
		return
	}
	if err := os.WriteFile(firewallAbgelehntPfad(), []byte(t.Format(time.RFC3339)+"\n"), 0o644); err != nil {
		log.Printf("Firewall: Ablehnung nicht gespeichert: %v", err)
	}
}

// firewallPruefen sorgt dafür, dass die eingehende Regel für den LAN-Zugang
// besteht: Ist sie da, geschieht nichts. Sonst fragt der Starter einmal per
// UAC; lehnt der Nutzer ab, fragt er 30 Tage lang nicht wieder. Blockiert
// (UAC-Dialog) und gehört deshalb in eine Goroutine; ein Fehler hier darf das
// Hosten nie beeinträchtigen: Läuft schon eine Prüfung, kehrt der Aufruf
// sofort zurück, und eine Panik wird nur geloggt.
func firewallPruefen() {
	if !firewallLaeuft.CompareAndSwap(false, true) {
		return
	}
	defer firewallLaeuft.Store(false)
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Firewall: Prüfung abgebrochen (Panik): %v", r)
		}
	}()
	firewallKernFn()
}

// firewallKern ist die Prüfung selbst.
func firewallKern() {
	if winsys.FirewallRegelDa() {
		return
	}
	jetzt := time.Now()
	if !winsys.FirewallFragen(jetzt, firewallAbgelehnt()) {
		return
	}
	log.Printf("Firewall: Regel %q fehlt, frage einmal per UAC", winsys.FirewallRegelName)
	if err := winsys.FirewallRegelAnlegen(); err != nil {
		log.Printf("Firewall: %v (frage 30 Tage nicht wieder)", err)
		firewallAbgelehntSpeichern(jetzt)
		return
	}
	log.Printf("Firewall: Regel %q angelegt", winsys.FirewallRegelName)
}
