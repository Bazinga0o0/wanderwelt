package mcserver

import (
	"log"
	"net/netip"
	"regexp"
)

// beitrittZeileRe ist die Zeile, die Minecraft beim Beitritt eines Spielers
// ins Log schreibt:
//
//	[hh:mm:ss] [Server thread/INFO]: Name[/IP:Port] logged in with entity id N at (x, y, z)
//
// IPv6-Adressen stehen in eckigen Klammern: Name[/[0:0:0:0:0:0:0:1]:Port].
//
// Gegen Fälschung im Chat: Eine Chatzeile steht im Log als "…]: <Name> Text",
// der Text einer Spielernachricht steht also nie direkt hinter "]: ", und eine
// Chatnachricht kann keinen Zeilenumbruch enthalten. Das Muster ist an beiden
// Enden verankert; der Name steht unmittelbar hinter "]: ".
var beitrittZeileRe = regexp.MustCompile(
	`^\[\d{2}:\d{2}:\d{2}\] \[Server thread/INFO\]: ([A-Za-z0-9_]{1,16})\[/(?:(\d{1,3}(?:\.\d{1,3}){3})|\[([0-9A-Fa-f:.]{2,45})\]):\d{1,5}\] logged in with entity id \d{1,10} at \([^\r\n]*\)$`)

// ParseBeitritt erkennt die Beitrittszeile (ohne Zeilenende) und liefert den
// Spielernamen und die Quelladresse der Verbindung (IPv6 in der kurzen Form,
// z. B. "::1"; eine als IPv6 abgebildete IPv4-Adresse wie "::ffff:127.0.0.2"
// kommt als IPv4 "127.0.0.2" zurück). ok ist false für alles andere, auch bei ungültiger Adresse.
func ParseBeitritt(line string) (name, ip string, ok bool) {
	m := beitrittZeileRe.FindStringSubmatch(line)
	if m == nil {
		return "", "", false
	}
	roh := m[2]
	if roh == "" {
		roh = m[3]
	}
	adr, err := netip.ParseAddr(roh)
	if err != nil {
		return "", "", false
	}
	return m[1], adr.Unmap().String(), true
}

// OnBeitritt setzt den Rückruf für Spielerbeitritte: Er bekommt den Namen und
// die Quelladresse aus der Log-Zeile (siehe ParseBeitritt). Der Rückruf läuft
// in einer eigenen Goroutine, nacheinander, und darf blockieren. Der Rückruf
// wird bei jeder Zeile neu gelesen, ein Wechsel gilt also sofort; fn == nil
// schaltet ihn ab.
func (f *fabric) OnBeitritt(fn func(name, ip string)) {
	f.mu.Lock()
	f.beitrittFn = fn
	f.mu.Unlock()
}

// beitrittZeilenHaken ist der Zeilen-Haken des Logs: Er erkennt Beitrittszeilen
// und reiht sie in ch ein, ohne je zu blockieren (die Ausgabe des Servers darf
// nie warten). Ist ch voll, geht die Zeile verloren und es steht im Log.
func beitrittZeilenHaken(ch chan<- [2]string) func(string) {
	return func(line string) {
		name, ip, ok := ParseBeitritt(line)
		if !ok {
			return
		}
		select {
		case ch <- [2]string{name, ip}:
		default:
			log.Printf("mcserver: Beitrittszeile verworfen (zu viele auf einmal): %s von %s", name, ip)
		}
	}
}

// starteBeitrittLauf ruft den Rückruf für jeden Wert aus ch auf, nacheinander,
// bis done geschlossen wird.
func (f *fabric) starteBeitrittLauf(ch <-chan [2]string, done <-chan struct{}) {
	go func() {
		for {
			select {
			case v := <-ch:
				f.mu.Lock()
				fn := f.beitrittFn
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

// zeilenHaken fasst mehrere Zeilen-Haken zu einem zusammen: Jede Zeile geht an
// alle, in der Reihenfolge der Argumente. nil-Haken werden übersprungen. Jeder
// Haken muss selbst nie blockieren.
func zeilenHaken(haken ...func(string)) func(string) {
	return func(line string) {
		for _, h := range haken {
			if h != nil {
				h(line)
			}
		}
	}
}
