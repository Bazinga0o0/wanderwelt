package mcserver

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// Echte Zeile der Mod (Smoke-Test mit Fabric 0.20.1, Minecraft 26.2).
const echteWeitenZeile = "[00:09:20] [Server thread/INFO]: [chatverlauf] Weiten gesetzt: Sicht 12, Simulation 9"

func TestParseWeitenZeileEchteZeile(t *testing.T) {
	s, m, ok := ParseWeitenZeile(echteWeitenZeile)
	if !ok || s != 12 || m != 9 {
		t.Fatalf("ParseWeitenZeile = %d, %d, %v", s, m, ok)
	}
}

// Nur genau das Format der Mod zählt. Chatzeilen, Ansagen und alles andere,
// das den Text enthält, dürfen nicht zählen.
func TestParseWeitenZeileLehntFremdesAb(t *testing.T) {
	const text = "[chatverlauf] Weiten gesetzt: Sicht 5, Simulation 5"
	const kopf = "[00:09:20] [Server thread/INFO]: [chatverlauf] Weiten gesetzt: "
	falsch := map[string]string{
		"Chat":                 "[00:09:20] [Server thread/INFO]: <Mallory> " + text,
		"Chat ohne Signatur":   "[00:09:20] [Server thread/INFO]: [Not Secure] <Mallory> " + text,
		"Ansage":               "[00:09:20] [Server thread/INFO]: [Not Secure] [Rcon] " + text,
		"Ansage ohne Hinweis":  "[00:09:20] [Server thread/INFO]: [Rcon] " + text,
		"anderer Thread":       "[00:09:20] [Netty Epoll Server IO #1/INFO]: " + text,
		"andere Stufe":         "[00:09:20] [Server thread/WARN]: " + text,
		"mit Logger":           "[00:09:20] [Server thread/INFO] (wanderwelt-chatverlauf) " + text,
		"ohne Zeitstempel":     "[Server thread/INFO]: " + text,
		"nur der Text":         text,
		"Text im Chat, vorn":   "<Mallory> [00:09:20] [Server thread/INFO]: " + text,
		"Zeitstempel kaputt":   "[0:09:20] [Server thread/INFO]: " + text,
		"Zeitstempel Buchst.":  "[aa:09:20] [Server thread/INFO]: " + text,
		"Präfix davor":         "x[00:09:20] [Server thread/INFO]: " + text,
		"Anhang":               echteWeitenZeile + " und mehr",
		"Anhang Zeilenumbruch": echteWeitenZeile + "\n[00:09:21] [Server thread/INFO]: <x> y",
		"Zeilenumbruch vorn":   "\n" + echteWeitenZeile,
		"Vorzeichen":           kopf + "Sicht -5, Simulation 5",
		"Plus":                 kopf + "Sicht +5, Simulation 5",
		"keine Zahl":           kopf + "Sicht x, Simulation 5",
		"Dezimal":              kopf + "Sicht 5.5, Simulation 5",
		"fehlende Simulation":  kopf + "Sicht 5",
		"zu viele Ziffern":     kopf + "Sicht 99999999999999999999, Simulation 5",
		"Kleinschreibung":      "[00:09:20] [Server thread/INFO]: [chatverlauf] weiten gesetzt: Sicht 5, Simulation 5",
		"Leerzeichen davor":    "[00:09:20] [Server thread/INFO]:  [chatverlauf] Weiten gesetzt: Sicht 5, Simulation 5",
		"leer":                 "",
	}
	for name, zeile := range falsch {
		if s, m, ok := ParseWeitenZeile(zeile); ok {
			t.Errorf("%s: als Weiten erkannt (%d, %d): %q", name, s, m, zeile)
		}
	}
}

// Zahlen außerhalb der Grenzen erkennt der Parser noch; geprüft wird später.
func TestParseWeitenZeileLiefertAuchGrenzfaelle(t *testing.T) {
	s, m, ok := ParseWeitenZeile("[00:09:20] [Server thread/INFO]: [chatverlauf] Weiten gesetzt: Sicht 0, Simulation 99")
	if !ok || s != 0 || m != 99 {
		t.Fatalf("ParseWeitenZeile = %d, %d, %v", s, m, ok)
	}
}

func sammler() (*logFile, *[]string) {
	var zeilen []string
	l := &logFile{}
	l.onLine = func(s string) { zeilen = append(zeilen, s) }
	return l, &zeilen
}

// Das Log reicht jede vollständige Zeile weiter, auch wenn die Ausgabe in
// beliebigen Stücken ankommt, mit \r\n (Windows) oder \n.
func TestLogFileZeilenAusStuecken(t *testing.T) {
	l, got := sammler()
	for _, p := range []string{"[1] a\r", "\n[2] b\n[3", "] c", "\r\n", "[4] ohne Ende"} {
		l.Write([]byte(p))
	}
	want := []string{"[1] a", "[2] b", "[3] c"}
	if strings.Join(*got, "|") != strings.Join(want, "|") {
		t.Fatalf("Zeilen %q, erwartet %q", *got, want)
	}
}

// Eine überlange Zeile wird verworfen (kein unbegrenzter Puffer), die
// nächste kommt wieder an.
func TestLogFileUeberlangeZeileWirdVerworfen(t *testing.T) {
	l, got := sammler()
	l.Write([]byte(strings.Repeat("x", 3*maxZeile)))
	l.Write([]byte("fortsetzung\nnaechste\n"))
	if len(*got) != 1 || (*got)[0] != "naechste" {
		t.Fatalf("Zeilen %q", *got)
	}
	if len(l.partial) > maxZeile {
		t.Fatalf("Puffer %d Bytes", len(l.partial))
	}
}

func TestLogFileOhneHakenIstUnveraendert(t *testing.T) {
	l := &logFile{}
	if n, err := l.Write([]byte("a\nb")); n != 3 || err != nil {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if len(l.partial) != 0 {
		t.Fatal("ohne Haken wird nichts gepuffert")
	}
}

// Der Weiten-Lauf leitet nur gültige Weiten-Zeilen an den Rückruf weiter,
// nacheinander und außerhalb des Schreibpfads des Logs.
func TestWeitenLaufLeitetNurEchteZeilenWeiter(t *testing.T) {
	var mu sync.Mutex
	var got [][2]int
	f := &fabric{}
	f.OnWeitenImSpiel(func(s, m int) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, [2]int{s, m})
	})
	ch := make(chan [2]int, 16)
	done := make(chan struct{})
	defer close(done)
	f.starteWeitenLauf(ch, done)
	onLine := weitenZeilenHaken(ch)
	onLine("[00:00:01] [Server thread/INFO]: <Mallory> [chatverlauf] Weiten gesetzt: Sicht 5, Simulation 5")
	onLine(echteWeitenZeile)
	onLine("[00:00:02] [Server thread/INFO]: [chatverlauf] Weiten gesetzt: Sicht 4, Simulation 20")
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n >= 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0] != [2]int{12, 9} || got[1] != [2]int{4, 20} {
		t.Fatalf("Rückruf bekam %v", got)
	}
}

// Ist der Puffer voll, blockiert der Haken nicht.
func TestWeitenZeilenHakenBlockiertNie(t *testing.T) {
	ch := make(chan [2]int, 1)
	onLine := weitenZeilenHaken(ch)
	for range 5 {
		onLine(echteWeitenZeile)
	}
	if len(ch) != 1 {
		t.Fatalf("Puffer %d", len(ch))
	}
}

// Vom Log bis in den Puffer: Windows-Zeilenenden, Stücke mitten in der Zeile,
// dazwischen Chat und Rauschen.
func TestLogFileBisInDenWeitenPuffer(t *testing.T) {
	ch := make(chan [2]int, 4)
	l := &logFile{onLine: weitenZeilenHaken(ch)}
	l.Write([]byte("[00:09:19] [Server thread/INFO]: <Mallory> " + echteWeitenZeile[len("[00:09:20] [Server thread/INFO]: "):] + "\r\n"))
	l.Write([]byte(echteWeitenZeile[:30]))
	l.Write([]byte(echteWeitenZeile[30:] + "\r\n[00:09:21] [Server thread/INFO]: [Rcon: Sichtweite 12, Simulationsweite 9]\r\n"))
	if len(ch) != 1 {
		t.Fatalf("%d Werte im Puffer, erwartet 1", len(ch))
	}
	if v := <-ch; v != [2]int{12, 9} {
		t.Fatalf("Wert %v", v)
	}
}
