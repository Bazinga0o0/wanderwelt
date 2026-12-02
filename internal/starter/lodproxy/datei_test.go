package lodproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

func leseDatei(t *testing.T, pfad string) Datei {
	t.Helper()
	var b []byte
	var err error
	for range 40 { // Windows: während des Umbenennens kurz gesperrt
		if b, err = os.ReadFile(pfad); err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	var d Datei
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		t.Fatalf("Datei nicht lesbar: %v\n%s", err, b)
	}
	return d
}

func TestDateiFormatUndInhalt(t *testing.T) {
	k := neuerKoord(t, "mc.one.example:15565", "w1")
	u := starte(t, map[string]*koord{"eins": k}, nil)
	// Die Abfrage der Gruppen beim Start läuft im Hintergrund: warten, bis die
	// Adresse in der Datei steht.
	var d Datei
	for i := 0; i < 100; i++ {
		d = leseDatei(t, u.d.Datei())
		if len(d.Gruppen) == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if d.Version != DateiVersion || !d.Laeuft || d.Port != u.d.Port() || d.Token != u.d.Token() || d.PID != os.Getpid() {
		t.Fatalf("Datei: %+v", d)
	}
	if len(d.Token) < 64 {
		t.Fatalf("Token zu kurz: %d", len(d.Token))
	}
	if len(d.Gruppen) != 1 || d.Gruppen[0].Adresse != "mc.one.example:15565" || d.Gruppen[0].Name != "eins" {
		t.Fatalf("Gruppen: %+v", d.Gruppen)
	}
	// Rohform: genau die Felder aus dem Vertrag.
	var roh map[string]any
	b, _ := os.ReadFile(u.d.Datei())
	if err := json.Unmarshal(b, &roh); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"version", "port", "token", "pid", "gruppen", "laeuft"} {
		if _, ok := roh[f]; !ok {
			t.Errorf("Feld %s fehlt", f)
		}
	}
	if roh["version"].(float64) != 1 {
		t.Errorf("version %v", roh["version"])
	}
}

func TestDateiWirdAktualisiert(t *testing.T) {
	k := neuerKoord(t, "", "w1") // Adresse zunächst unbekannt
	u := starte(t, map[string]*koord{"eins": k}, nil)
	time.Sleep(300 * time.Millisecond)
	if d := leseDatei(t, u.d.Datei()); len(d.Gruppen) != 0 || !d.Laeuft || d.Token != u.d.Token() {
		t.Fatalf("Datei: %+v", d)
	}
	// Die Adresse wird bekannt (Gruppe vom Koordinator geändert): nach der
	// nächsten Abfrage steht sie in der Datei; Port und Token bleiben.
	k.setze(func(k *koord) { k.adresse = "mc.neu.example:1" })
	u.uhrVor(time.Minute)
	u.q.AlleAktualisieren(t.Context())
	d := leseDatei(t, u.d.Datei())
	if len(d.Gruppen) != 1 || d.Gruppen[0].Adresse != "mc.neu.example:1" || d.Port != u.d.Port() || d.Token != u.d.Token() {
		t.Fatalf("Datei nach Änderung: %+v", d)
	}
	// Gruppe wird entfernt: fällt aus der Datei.
	u.gmu.Lock()
	delete(u.gruppe, "eins")
	u.gmu.Unlock()
	u.uhrVor(2 * time.Minute)
	u.q.AlleAktualisieren(t.Context())
	if d := leseDatei(t, u.d.Datei()); len(d.Gruppen) != 0 {
		t.Fatalf("entfernte Gruppe noch in der Datei: %+v", d)
	}
}

func TestDateiUeberschreibtAlteDatei(t *testing.T) {
	pfad := filepath.Join(t.TempDir(), DateiName)
	os.WriteFile(pfad, []byte(`{"version":1,"laeuft":true,"port":1,"token":"alt","pid":1,"gruppen":[]}`), 0o600)
	k := neuerKoord(t, serverEins)
	q := &Gruppenquelle{Liste: func() []group.Entry { return []group.Entry{k.eintrag("eins")} }}
	d, err := Starten(DienstOptionen{Aufloeser: q, Datei: pfad, Logf: func(string, ...any) {}, Aktualisierung: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Beenden()
	got := leseDatei(t, pfad)
	if got.Token == "alt" || got.Port != d.Port() || got.PID != os.Getpid() {
		t.Fatalf("alte Datei nicht ersetzt: %+v", got)
	}
}

func TestDateiWirdBeimBeendenGeloescht(t *testing.T) {
	u, _ := eine(t)
	if _, err := os.Stat(u.d.Datei()); err != nil {
		t.Fatal(err)
	}
	u.d.Beenden()
	if _, err := os.Stat(u.d.Datei()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Datei nach Beenden noch da: %v", err)
	}
	// Auch kein Temp-Rest.
	ents, _ := os.ReadDir(filepath.Dir(u.d.Datei()))
	for _, e := range ents {
		t.Errorf("Rest im Ordner: %s", e.Name())
	}
}

func TestDateiUngueltigMarkierenWennLoeschenScheitert(t *testing.T) {
	pfad := filepath.Join(t.TempDir(), DateiName)
	s := &dateiSchreiber{pfad: pfad, entferne: func(string) error { return errors.New("gesperrt") }}
	if err := s.schreiben(Datei{Version: 1, Laeuft: true, Port: 4711, Token: "geheim-geheim", PID: 7, Gruppen: []DateiGruppe{{Adresse: "a:1", Name: "n"}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.entfernen(7); err != nil {
		t.Fatal(err)
	}
	d := leseDatei(t, pfad)
	if d.Laeuft || d.Token != "" || d.Port != 0 || len(d.Gruppen) != 0 || d.Version != 1 {
		t.Fatalf("Datei nicht als ungültig markiert: %+v", d)
	}
	b, _ := os.ReadFile(pfad)
	if strings.Contains(string(b), "geheim") {
		t.Fatalf("Geheimnis steht noch in der Datei: %s", b)
	}
	// Danach schreibt dieser Schreiber nichts mehr (kein spätes Wiederbeleben).
	if err := s.schreiben(Datei{Version: 1, Laeuft: true, Port: 1, Token: "neu", PID: 7}); err != nil {
		t.Fatal(err)
	}
	if d := leseDatei(t, pfad); d.Laeuft {
		t.Fatalf("Datei nach Entfernen wiederbelebt: %+v", d)
	}
}

func TestStartScheitertOhneSchreibbareDatei(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "datei")
	os.WriteFile(blocker, []byte("x"), 0o600)
	k := neuerKoord(t, serverEins)
	q := &Gruppenquelle{Liste: func() []group.Entry { return []group.Entry{k.eintrag("eins")} }}
	// Elternordner ist eine Datei: Datei nicht schreibbar.
	d, err := Starten(DienstOptionen{Aufloeser: q, Datei: filepath.Join(blocker, DateiName), Logf: func(string, ...any) {}})
	if err == nil {
		d.Beenden()
		t.Fatal("Start ohne schreibbare Datei darf nicht gelingen (die Mod fände den Dienst nicht)")
	}
}

func TestDateiAtomar(t *testing.T) {
	pfad := filepath.Join(t.TempDir(), DateiName)
	s := &dateiSchreiber{pfad: pfad}
	gross := strings.Repeat("n", 3<<20) // groß, damit ein nicht atomares Schreiben (kürzen, dann füllen) sichtbar lang dauert
	datei := func(i int) Datei {
		return Datei{Version: 1, Laeuft: true, Port: i, Token: strings.Repeat("a", 64), PID: 1, Gruppen: []DateiGruppe{{Adresse: "x:1", Name: gross}}}
	}
	if err := s.schreiben(datei(1)); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	var bad string
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			time.Sleep(time.Millisecond) // wie eine Mod, die gelegentlich liest
			b, err := os.ReadFile(pfad)
			if err != nil {
				continue // Windows: kurz gesperrt beim Umbenennen
			}
			var d Datei
			if err := json.Unmarshal(b, &d); err != nil || d.Port == 0 || len(d.Token) != 64 {
				bad = fmt.Sprintf("%d Bytes, Fehler %v", len(b), err)
				return
			}
		}
	}()
	for i := 2; i < 16; i++ {
		if err := s.schreiben(datei(i)); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	<-done
	if bad != "" {
		t.Fatalf("ein Leser sah eine unvollständige Datei: %s", bad)
	}
	// Unveränderter Inhalt wird nicht neu geschrieben (Änderungszeit bleibt).
	fi1, _ := os.Stat(pfad)
	time.Sleep(20 * time.Millisecond)
	s.schreiben(datei(15))
	fi2, _ := os.Stat(pfad)
	if !fi1.ModTime().Equal(fi2.ModTime()) {
		t.Error("unveränderte Datei wurde neu geschrieben")
	}
	// Keine Temp-Reste.
	ents, _ := os.ReadDir(filepath.Dir(pfad))
	if len(ents) != 1 {
		t.Errorf("Ordner enthält %d Dateien: %v", len(ents), ents)
	}
}

// TestDateiRechte prüft, dass nur das eigene Konto die Datei lesen darf.
func TestDateiRechte(t *testing.T) {
	pfad := filepath.Join(t.TempDir(), DateiName)
	s := &dateiSchreiber{pfad: pfad}
	if err := s.schreiben(Datei{Version: 1, Laeuft: true, Port: 1, Token: "x", PID: 1}); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(pfad)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("Modus %v, erwartet 0600", fi.Mode().Perm())
		}
		return
	}
	// Windows: ACL der Datei. Vererbung ist entfernt, nur das eigene Konto
	// (und, vom System nicht abzuwählen, SYSTEM/Administratoren? nein: nur wir)
	// hat einen Eintrag.
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "icacls.exe"), pfad).CombinedOutput()
	if err != nil {
		t.Fatalf("icacls: %v %s", err, out)
	}
	text := string(out)
	// icacls gibt in der OEM-Codepage aus: nur den ASCII-Anfang des Namens vergleichen.
	name := u.Username
	for i, r := range name {
		if r > 127 {
			name = name[:i]
			break
		}
	}
	eintraege := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), pfad))
		if strings.Contains(line, ":(") {
			eintraege++
			if !strings.HasPrefix(strings.ToLower(line), strings.ToLower(name)) {
				t.Errorf("fremder Eintrag in der ACL: %q", line)
			}
		}
	}
	if eintraege != 1 {
		t.Fatalf("ACL hat %d Einträge, erwartet genau einen (das eigene Konto):\n%s", eintraege, text)
	}
	for _, schlecht := range []string{"Everyone", "BUILTIN\\Users", "Authenticated Users", "(I)"} {
		if strings.Contains(text, schlecht) {
			t.Errorf("ACL enthält %q:\n%s", schlecht, text)
		}
	}
	// Auch die Datei des Dienstes (über Starten geschrieben) hat diese Rechte
	// (gleicher Weg), und die Temp-Datei hatte sie schon vor dem Inhalt.
}
