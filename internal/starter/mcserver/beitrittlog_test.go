package mcserver

import (
	"sync"
	"testing"
	"time"
)

func TestParseBeitritt(t *testing.T) {
	const pre = "[12:00:01] [Server thread/INFO]: "
	tests := []struct {
		zeile    string
		name, ip string
		ok       bool
	}{
		{pre + "Alex[/127.0.0.2:51234] logged in with entity id 42 at (1.5, 64.0, 2.5)", "Alex", "127.0.0.2", true},
		{pre + "Bo_b[/127.0.0.1:6000] logged in with entity id 7 at (0.0, 70.0, 0.0)", "Bo_b", "127.0.0.1", true},
		{pre + "Alex[/[0:0:0:0:0:0:0:1]:5000] logged in with entity id 1 at (0.0, 70.0, 0.0)", "Alex", "::1", true},
		// IPv4 als IPv6 abgebildet (Dual-Stack-Socket): wie die IPv4-Adresse.
		{pre + "Alex[/[::ffff:127.0.0.2]:5] logged in with entity id 1 at (0.0, 70.0, 0.0)", "Alex", "127.0.0.2", true},
		{pre + "Alex[/[0:0:0:0:0:ffff:7f00:1]:5] logged in with entity id 1 at (0.0, 70.0, 0.0)", "Alex", "127.0.0.1", true},
		// Chat-Fälschung: Die Nachricht beginnt nicht direkt mit dem Namen.
		{pre + "<Alex> Alex[/1.2.3.4:5] logged in with entity id 1 at (0.0, 70.0, 0.0)", "", "", false},
		{pre + "[Not Secure] <Alex> Alex[/1.2.3.4:5] logged in with entity id 1 at (0.0, 70.0, 0.0)", "", "", false},
		{"Alex[/1.2.3.4:5] logged in with entity id 1 at (0.0, 70.0, 0.0)", "", "", false},
		{pre + "Alex joined the game", "", "", false},
		// Keine gültige Adresse.
		{pre + "Alex[/999.1.1.1:5] logged in with entity id 1 at (0.0, 70.0, 0.0)", "", "", false},
		{pre + "Alex[/[nicht-ipv6]:5] logged in with entity id 1 at (0.0, 70.0, 0.0)", "", "", false},
		// Nichts dahinter oder davor erlaubt: kein Zeilenende im Namen.
		{pre + "Alex[/1.2.3.4:5] logged in with entity id x at (0.0, 70.0, 0.0)", "", "", false},
		{"", "", "", false},
	}
	for _, tc := range tests {
		name, ip, ok := ParseBeitritt(tc.zeile)
		if name != tc.name || ip != tc.ip || ok != tc.ok {
			t.Errorf("ParseBeitritt(%q) = %q, %q, %v; erwartet %q, %q, %v",
				tc.zeile, name, ip, ok, tc.name, tc.ip, tc.ok)
		}
	}
}

const echteBeitrittZeile = "[12:00:01] [Server thread/INFO]: Alex[/127.0.0.2:51234] logged in with entity id 42 at (1.5, 64.0, 2.5)"

// Der Lauf leitet nur echte Beitrittszeilen an den Rückruf weiter, nacheinander.
func TestBeitrittLaufLeitetNurEchteZeilenWeiter(t *testing.T) {
	var mu sync.Mutex
	var got [][2]string
	f := &fabric{}
	f.OnBeitritt(func(name, ip string) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, [2]string{name, ip})
	})
	ch := make(chan [2]string, 16)
	done := make(chan struct{})
	defer close(done)
	f.starteBeitrittLauf(ch, done)
	onLine := beitrittZeilenHaken(ch)
	onLine("[12:00:00] [Server thread/INFO]: <Mallory> Alex[/1.2.3.4:5] logged in with entity id 1 at (0.0, 0.0, 0.0)")
	onLine(echteBeitrittZeile)
	onLine("[12:00:02] [Server thread/INFO]: Bo_b[/127.0.0.1:6000] logged in with entity id 7 at (0.0, 70.0, 0.0)")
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
	if len(got) != 2 || got[0] != [2]string{"Alex", "127.0.0.2"} || got[1] != [2]string{"Bo_b", "127.0.0.1"} {
		t.Fatalf("Rückruf bekam %v", got)
	}
}

// Ist der Puffer voll, blockiert der Haken nicht.
func TestBeitrittZeilenHakenBlockiertNie(t *testing.T) {
	ch := make(chan [2]string, 1)
	onLine := beitrittZeilenHaken(ch)
	for range 5 {
		onLine(echteBeitrittZeile)
	}
	if len(ch) != 1 {
		t.Fatalf("Puffer %d", len(ch))
	}
}

// Beide Haken bekommen jede Zeile.
func TestZeilenHakenKombiniert(t *testing.T) {
	var a, b []string
	h := zeilenHaken(
		func(s string) { a = append(a, s) },
		nil,
		func(s string) { b = append(b, s) },
	)
	h("x")
	h("y")
	if len(a) != 2 || len(b) != 2 || a[1] != "y" || b[0] != "x" {
		t.Fatalf("a=%v b=%v", a, b)
	}
}

// Vom Log bis in den Puffer: beide Haken kombiniert, Zeilen in Stücken.
func TestLogFileBisInDenBeitrittPuffer(t *testing.T) {
	weiten := make(chan [2]int, 4)
	beitritt := make(chan [2]string, 4)
	l := &logFile{onLine: zeilenHaken(weitenZeilenHaken(weiten), beitrittZeilenHaken(beitritt))}
	l.Write([]byte(echteBeitrittZeile[:40]))
	l.Write([]byte(echteBeitrittZeile[40:] + "\r\n" + echteWeitenZeile + "\r\n"))
	if len(beitritt) != 1 || len(weiten) != 1 {
		t.Fatalf("Beitritt %d, Weiten %d; erwartet je 1", len(beitritt), len(weiten))
	}
	if v := <-beitritt; v != [2]string{"Alex", "127.0.0.2"} {
		t.Fatalf("Wert %v", v)
	}
}
