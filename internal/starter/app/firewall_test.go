package app

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// In Tests nie die echte Firewall-Prüfung: Sie öffnet unter Windows eine
// UAC-Abfrage. startHost ruft nur firewallPruefenFn auf.
func init() { firewallPruefenFn = func() {} }

// mitFirewallKern ersetzt die eigentliche Prüfung (die UAC-Abfrage) für den
// Test.
func mitFirewallKern(t *testing.T, fn func()) {
	t.Helper()
	alt := firewallKernFn
	firewallKernFn = fn
	t.Cleanup(func() { firewallKernFn = alt })
}

// Zwei gleichzeitige Prüfungen öffnen nie zwei UAC-Abfragen: Die zweite
// kehrt sofort zurück, und danach ist wieder eine Prüfung möglich.
func TestFirewallPruefenNurEinmalGleichzeitig(t *testing.T) {
	var aufrufe atomic.Int32
	laeuft := make(chan struct{})
	weiter := make(chan struct{})
	mitFirewallKern(t, func() {
		if aufrufe.Add(1) == 1 {
			close(laeuft)
			<-weiter
		}
	})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); firewallPruefen() }()
	<-laeuft
	zweite := make(chan struct{})
	go func() { firewallPruefen(); close(zweite) }()
	select {
	case <-zweite:
	case <-time.After(5 * time.Second):
		t.Fatal("zweite Prüfung wartet statt sofort zurückzukehren")
	}
	close(weiter)
	wg.Wait()
	if n := aufrufe.Load(); n != 1 {
		t.Fatalf("Kern %d-mal aufgerufen, erwartet 1", n)
	}
	firewallPruefen()
	if n := aufrufe.Load(); n != 2 {
		t.Fatalf("Kern nach Ende der ersten Prüfung %d-mal aufgerufen, erwartet 2", n)
	}
}

// Eine Panik in der Prüfung wird abgefangen (sie darf den Starter nie
// beenden) und gibt die Sperre wieder frei.
func TestFirewallPruefenPanikWirdAbgefangen(t *testing.T) {
	var aufrufe atomic.Int32
	mitFirewallKern(t, func() {
		if aufrufe.Add(1) == 1 {
			panic("kaputt")
		}
	})
	firewallPruefen() // darf nicht paniken
	firewallPruefen()
	if n := aufrufe.Load(); n != 2 {
		t.Fatalf("Kern %d-mal aufgerufen, erwartet 2 (Sperre nach Panik frei)", n)
	}
}
