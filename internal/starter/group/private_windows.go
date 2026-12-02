package group

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"syscall"
)

// restrictToOwner entfernt die vererbten Rechte von path und lässt nur das
// aktuelle Windows-Konto zu. Liegt die Datei in einem Ordner ohne vererbbare
// Einträge, hat sie beim Anlegen die Standardrechte des Prozesses bekommen
// (SYSTEM und Administratoren als eigene, nicht geerbte Einträge); die nimmt
// der zweite Schritt weg (feste Kennungen, unabhängig von der Sprache).
func restrictToOwner(path string) error {
	u, err := user.Current()
	if err != nil {
		return err
	}
	for _, args := range [][]string{
		{path, "/inheritance:r", "/grant:r", u.Username + ":F"},
		// S-1-5-18 = SYSTEM, S-1-5-32-544 = Administratoren.
		{path, "/remove:g", "*S-1-5-18", "*S-1-5-32-544"},
	} {
		cmd := exec.Command(icaclsPath(), args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("icacls: %w: %s", err, out)
		}
	}
	return nil
}

// icaclsPath: das Systemprogramm aus System32, nicht per PATH gesucht.
func icaclsPath() string {
	if root := os.Getenv("SystemRoot"); root != "" {
		return filepath.Join(root, "System32", "icacls.exe")
	}
	return "icacls"
}
