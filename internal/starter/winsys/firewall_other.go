//go:build !windows

package winsys

// FirewallRegelDa: außerhalb von Windows gibt es nichts anzulegen.
func FirewallRegelDa() bool { return true }

// FirewallRegelAnlegen gibt es nur unter Windows.
func FirewallRegelAnlegen() error { return ErrUnsupported }
