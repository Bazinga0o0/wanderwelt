package mcserver

import (
	"log"
	"regexp"
	"strconv"
)

// weitenZeileRe ist die Zeile, die die Server-Mod (wanderwelt-chatverlauf ab
// 1.2.0) ins Log schreibt, wenn jemand die Weiten ändert (Konsole oder Op im
// Spiel):
//
//	[hh:mm:ss] [Server thread/INFO]: [chatverlauf] Weiten gesetzt: Sicht N, Simulation M
//
// Das ist das echte Format des Fabric-Servers (Smoke-Test, Minecraft 26.2):
// Zeitstempel, Thread/Stufe, Doppelpunkt, dann der Text; der Logger-Name der
// Mod steht nicht in der Zeile, "[chatverlauf]" ist Teil ihres Textes.
//
// Gegen Fälschung im Chat: Der Server schreibt eine Chatzeile immer als
// "…]: <Name> Text" (oder "…]: [Not Secure] <Name> Text"), Ansagen als
// "…]: [Rcon] Text". Der Text einer Spielernachricht steht also nie direkt
// hinter "]: ", und eine Chatnachricht kann keinen Zeilenumbruch enthalten.
// Das Muster ist an beiden Enden verankert und lässt nichts davor oder
// dahinter zu.
var weitenZeileRe = regexp.MustCompile(
	`^\[\d{2}:\d{2}:\d{2}\] \[Server thread/INFO\]: \[chatverlauf\] Weiten gesetzt: Sicht (\d{1,9}), Simulation (\d{1,9})$`)

// ParseWeitenZeile erkennt die Weiten-Zeile der Mod (ohne Zeilenende). ok ist
// false für alles andere. Die Werte sind nur Zahlen; ob sie in
// MinWeite–MaxWeite liegen, prüft der Aufrufer.
func ParseWeitenZeile(line string) (sicht, simulation int, ok bool) {
	m := weitenZeileRe.FindStringSubmatch(line)
	if m == nil {
		return 0, 0, false
	}
	sicht, err1 := strconv.Atoi(m[1])
	simulation, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return sicht, simulation, true
}

// OnWeitenImSpiel setzt den Rückruf für Weiten-Änderungen, die nicht vom
// Starter kommen (ein Op im Spiel oder die Konsole): Er bekommt die Werte der
// Mod-Zeile (siehe ParseWeitenZeile), ungeprüft auf Grenzen. Der Rückruf läuft
// in einer eigenen Goroutine, nacheinander, und darf blockieren. Gilt für den
// nächsten Start; fn == nil schaltet ihn ab.
func (f *fabric) OnWeitenImSpiel(fn func(sicht, simulation int)) {
	f.mu.Lock()
	f.weitenFn = fn
	f.mu.Unlock()
}

// weitenZeilenHaken ist der Zeilen-Haken des Logs: Er erkennt Weiten-Zeilen
// und reiht sie in ch ein, ohne je zu blockieren (die Ausgabe des Servers darf
// nie warten). Ist ch voll, geht die Zeile verloren und es steht im Log.
func weitenZeilenHaken(ch chan<- [2]int) func(string) {
	return func(line string) {
		sicht, sim, ok := ParseWeitenZeile(line)
		if !ok {
			return
		}
		select {
		case ch <- [2]int{sicht, sim}:
		default:
			log.Printf("mcserver: Weiten-Zeile verworfen (zu viele auf einmal): Sicht %d, Simulation %d", sicht, sim)
		}
	}
}

// starteWeitenLauf ruft den Rückruf für jeden Wert aus ch auf, nacheinander,
// bis done geschlossen wird.
func (f *fabric) starteWeitenLauf(ch <-chan [2]int, done <-chan struct{}) {
	go func() {
		for {
			select {
			case v := <-ch:
				f.mu.Lock()
				fn := f.weitenFn
				f.mu.Unlock()
				if fn != nil {
					fn(v[0], v[1])
				}
			case <-done:
				return
			}
		}
	}()
}
