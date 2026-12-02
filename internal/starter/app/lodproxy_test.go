package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/lodproxy"
)

// TestStartLodProxy: Der Starter schreibt beim Start Port und Geheimnis in
// lodsync-starter.json (Home) und entfernt die Datei beim Beenden.
func TestStartLodProxy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WANDERWELT_HOME", home)
	a := &App{}
	stop := a.startLodProxy()
	pfad := filepath.Join(home, lodproxy.DateiName)
	b, err := os.ReadFile(pfad)
	if err != nil {
		stop()
		t.Fatalf("Datei fehlt: %v", err)
	}
	var d lodproxy.Datei
	if err := json.Unmarshal(b, &d); err != nil || !d.Laeuft || d.Port <= 0 || len(d.Token) < 64 || d.PID != os.Getpid() {
		stop()
		t.Fatalf("Datei: %+v %v", d, err)
	}
	stop()
	if _, err := os.Stat(pfad); !os.IsNotExist(err) {
		t.Fatalf("Datei nach dem Beenden noch da: %v", err)
	}
}
