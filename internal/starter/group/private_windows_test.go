package group

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

// Liegt eine Datei in einem Ordner ohne vererbbare Einträge (so sieht es
// etwa im Temp-Ordner des GitHub-Runners aus), bekommt sie beim Anlegen die
// Standardrechte des Prozesses (SYSTEM, Administratoren, Konto). WritePrivateFile
// muss danach trotzdem nur das eigene Konto übrig lassen.
func TestWritePrivateFileOhneVererbbareEintraege(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	icacls := icaclsPath()
	// Vererbung am Ordner aus, nur das eigene Konto, ohne (OI)(CI).
	if out, err := exec.Command(icacls, dir, "/inheritance:r", "/grant:r", u.Username+":F").CombinedOutput(); err != nil {
		t.Fatalf("icacls Ordner: %v %s", err, out)
	}
	pfad := filepath.Join(dir, "geheim.json")
	if err := WritePrivateFile(pfad, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(pfad); err != nil || string(b) != "x" {
		t.Fatalf("lesen: %v %q", err, b)
	}
	out, err := exec.Command(icacls, pfad).CombinedOutput()
	if err != nil {
		t.Fatalf("icacls: %v %s", err, out)
	}
	name := u.Username
	for i, r := range name {
		if r > 127 {
			name = name[:i]
			break
		}
	}
	n := 0
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), pfad))
		if strings.Contains(line, ":(") {
			n++
			if !strings.HasPrefix(strings.ToLower(line), strings.ToLower(name)) {
				t.Errorf("fremder Eintrag in der ACL: %q", line)
			}
		}
	}
	if n != 1 {
		t.Fatalf("ACL hat %d Einträge, erwartet genau einen:\n%s", n, out)
	}
}
