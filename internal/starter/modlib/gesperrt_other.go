//go:build !windows

package modlib

// systemGesperrt: Außerhalb von Windows gibt es keine Sperren dieser Art.
func systemGesperrt(error) bool { return false }
