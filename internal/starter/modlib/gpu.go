package modlib

import (
	"context"
	"regexp"
	"strings"
	"time"
)

// GPU ist das Ergebnis der Grafikkarten-Erkennung (nur ein Vorschlag: auf
// Notebooks mit Intel und NVIDIA läuft Minecraft oft auf der Intel-Karte).
type GPU struct {
	// Karten: die Namen der Grafikadapter (leer, wenn die Abfrage scheiterte).
	Karten []string
	// NVIDIA: mindestens eine Karte mit Mesh-Shadern (Turing/GTX 16xx und neuer).
	NVIDIA bool
	// Unbekannt: die Abfrage ist gescheitert oder liefert nichts.
	Unbekannt bool
	// Fehler: der Grund, wenn Unbekannt (für das Log).
	Fehler string
}

// Bedingungen macht daraus die Angaben für Plan und Zustand.
func (g GPU) Bedingungen() Bedingungen { return Bedingungen{NVIDIA: g.NVIDIA, Unbekannt: g.Unbekannt} }

// GPUAbfrage liefert die Namen der Grafikadapter.
type GPUAbfrage func(ctx context.Context) ([]string, error)

// ErkenneGPU fragt die Adapter ab (höchstens 10 s). Ein Fehler oder eine
// leere Antwort heißt „unbekannt“, nie „keine NVIDIA-Karte“.
func ErkenneGPU(ctx context.Context, abfrage GPUAbfrage) GPU {
	if abfrage == nil {
		abfrage = StandardGPUAbfrage
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	namen, err := abfrage(ctx)
	var karten []string
	for _, n := range namen {
		if n = strings.TrimSpace(kurz(n)); n != "" {
			karten = append(karten, n)
		}
	}
	if err != nil || len(karten) == 0 {
		g := GPU{Unbekannt: true, Fehler: "keine Antwort der Abfrage"}
		if err != nil {
			g.Fehler = kurz(err.Error())
		}
		return g
	}
	g := GPU{Karten: karten}
	for _, k := range karten {
		if MeshShaderKarte(k) {
			g.NVIDIA = true
		}
	}
	return g
}

var (
	nvidiaRTX  = regexp.MustCompile(`\bRTX\b`)                        // GeForce RTX, Quadro RTX, TITAN RTX, RTX A-Serie
	nvidiaGTX  = regexp.MustCompile(`\bGTX 16\d\d\b`)                 // GTX 1650/1660 (Turing)
	nvidiaTSer = regexp.MustCompile(`\b(?:T[1-9]\d{2,3}|TESLA T4)\b`) // Quadro T1000, NVIDIA T400, Tesla T4
)

// MeshShaderKarte erkennt am Namen eine NVIDIA-Karte mit Mesh-Shadern: RTX
// (GeForce, Quadro, TITAN, RTX A), GTX 16xx und die T-Serie (T400 …). Reine
// Namensregel; AMD und Intel gelten nie.
func MeshShaderKarte(name string) bool {
	n := strings.ToUpper(name)
	if !strings.Contains(n, "NVIDIA") && !strings.Contains(n, "GEFORCE") && !strings.Contains(n, "QUADRO") &&
		!strings.Contains(n, "TITAN") && !strings.Contains(n, "TESLA") && !strings.Contains(n, "RTX") && !strings.Contains(n, "GTX") {
		return false
	}
	if strings.Contains(n, "AMD") || strings.Contains(n, "RADEON") || strings.Contains(n, "INTEL") {
		return false
	}
	return nvidiaRTX.MatchString(n) || nvidiaGTX.MatchString(n) || nvidiaTSer.MatchString(n) && (strings.Contains(n, "QUADRO") || strings.Contains(n, "NVIDIA") || strings.Contains(n, "TESLA"))
}
