//go:build !windows

package modlib

import (
	"context"
	"errors"
)

// StandardGPUAbfrage: außerhalb von Windows gibt es keine Abfrage (Ergebnis:
// unbekannt).
func StandardGPUAbfrage(context.Context) ([]string, error) {
	return nil, errors.New("Grafikkarten-Abfrage nur unter Windows")
}
