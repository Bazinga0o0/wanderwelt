package host

import (
	"fmt"
	"io"
	"log"
	"net"
	"regexp"
	"strings"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/lanweiter"
)

// LAN-Umleitung: Mitspieler im selben Netz wie der Host verbinden sich über
// den Tunnel, der Host schickt sie nach dem Beitritt per /transfer an seine
// LAN-Adresse. Die Sitzung startet dafür beim Serverstart den
// LAN-Weiterleiter (Deps.LanWeiterleiter), meldet dessen Adresse im
// Lebenszeichen (sobald der Koordinator das Feld kennt) und leitet die Namen
// weiter, die der Koordinator in lan_players nennt – je Name höchstens
// einmal, bis er über den Weiterleiter angekommen ist, und nur Verbindungen,
// die nicht schon über den Weiterleiter (lanweiter.Quelle) kamen.

// lanNameRe: gültige Minecraft-Namen; nur sie gehen in den Befehl.
var lanNameRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

// lanBeitritt ist der letzte Beitritt eines Namens.
type lanBeitritt struct {
	name string // wie im Server-Log (Groß-/Kleinschreibung)
	ip   string // Quelladresse der Verbindung
}

// lanState ist der Zustand der LAN-Umleitung einer Sitzung (nur in der
// Schleife).
type lanState struct {
	addr   string    // Adresse des Weiterleiters ("ip:port"); leer: aus
	closer io.Closer // schließt den Weiterleiter; nil: keiner offen
	// coordOK: Der Koordinator kennt lan_address (LanOK im letzten
	// Lebenszeichen); ein älterer lehnt das Feld ab, darum sendet die
	// Sitzung es erst dann.
	coordOK bool
	// gemeldet: Namen (klein) aus lan_players des letzten Lebenszeichens.
	gemeldet map[string]bool
	// letzte: der letzte Beitritt je Name (klein).
	letzte map[string]lanBeitritt
	// erledigt: Namen (klein), die schon weitergeschickt wurden (auch bei
	// Fehlschlag des Befehls); ein Beitritt über den Weiterleiter löscht den
	// Eintrag.
	erledigt map[string]bool
}

// lanStart öffnet den LAN-Weiterleiter (Deps.LanWeiterleiter, nil: aus). Ein
// Fehler steht nur im Log; die Sitzung hostet ohne Umleitung weiter.
func (s *Session) lanStart() {
	if s.d.LanWeiterleiter == nil {
		return
	}
	addr, closer, err := s.d.LanWeiterleiter()
	if err != nil {
		log.Printf("host: LAN-Weiterleiter nicht gestartet, keine Umleitung ins LAN: %v", err)
		return
	}
	s.lan.addr, s.lan.closer = addr, closer
	log.Printf("host: LAN-Weiterleiter läuft auf %s", addr)
}

// lanStop schließt den Weiterleiter (mehrfach aufrufbar). Ohne Weiterleiter
// gibt es nichts mehr zu melden oder weiterzuschicken.
func (s *Session) lanStop() {
	s.lan.addr = ""
	if c := s.lan.closer; c != nil {
		s.lan.closer = nil
		if err := c.Close(); err != nil {
			log.Printf("host: LAN-Weiterleiter nicht sauber geschlossen: %v", err)
		}
	}
}

// lanAddress ist die Adresse für das Lebenszeichen: nur, solange der
// Weiterleiter läuft, die Sitzung hostet und der Koordinator das Feld kennt.
func (s *Session) lanAddress() string {
	if !s.lan.coordOK || !s.active() {
		return ""
	}
	return s.lan.addr
}

// lanHeartbeat wertet LanOK und LanPlayers einer Antwort aus (resp nil: ein
// älterer Koordinator) und schickt Namen weiter, die schon in der
// Spielerliste stehen.
func (s *Session) lanHeartbeat(ok bool, players []string) {
	s.lan.coordOK = ok
	s.lan.gemeldet = nil
	if len(players) > 0 {
		s.lan.gemeldet = make(map[string]bool, len(players))
		for _, n := range players {
			s.lan.gemeldet[strings.ToLower(n)] = true
		}
	}
	s.lanPruefen()
}

// Beitritt meldet einen Spielerbeitritt (Name und Quelladresse aus dem
// Server-Log). Von außen aufrufbar (aus beliebiger Goroutine); die Arbeit
// läuft in der Schleife.
func (s *Session) Beitritt(name, ip string) {
	s.post(func() { s.lanBeitritt(name, ip) })
}

// lanBeitritt ist Beitritt in der Schleife.
func (s *Session) lanBeitritt(name, ip string) {
	if s.lan.letzte == nil {
		s.lan.letzte = map[string]lanBeitritt{}
	}
	key := strings.ToLower(name)
	s.lan.letzte[key] = lanBeitritt{name: name, ip: ip}
	if ip == lanweiter.Quelle {
		// Die Ankunft über den Weiterleiter beweist, dass der Transfer
		// geklappt hat: Die Sperre fällt, damit derselbe Spieler beim
		// nächsten Beitritt über die Domain (Relog, Absturz) wieder
		// umgeleitet wird. Kommt er ohne LAN-Ankunft über 127.0.0.1
		// zurück, bleibt sie (kein Loop bei kaputter Weiterleitung).
		delete(s.lan.erledigt, key)
		log.Printf("LAN: %s kam über den Weiterleiter", name)
	}
	// Der Name ist gerade beigetreten, also online – auch wenn die
	// Spielerliste ihn noch nicht kennt.
	s.lanWeiter(key)
}

// lanPruefen schickt alle weiter, die der Koordinator meldet, deren Beitritt
// bekannt ist und die laut Spielerliste noch online sind.
func (s *Session) lanPruefen() {
	if s.lan.addr == "" || len(s.lan.gemeldet) == 0 {
		return
	}
	for _, n := range s.players {
		s.lanWeiter(strings.ToLower(n))
	}
}

// lanWeiter schickt den Spieler key (klein) per transfer an die LAN-Adresse,
// wenn alle Bedingungen gelten.
func (s *Session) lanWeiter(key string) {
	if s.lan.addr == "" || !s.active() || s.ho != nil {
		return // keine Umleitung, kein Server oder Übergabe läuft
	}
	if !s.lan.gemeldet[key] || s.lan.erledigt[key] {
		return
	}
	b, ok := s.lan.letzte[key]
	if !ok || b.ip == lanweiter.Quelle || !lanNameRe.MatchString(b.name) {
		return // Beitritt unbekannt, schon über den Weiterleiter, ungültiger Name
	}
	host, port, err := net.SplitHostPort(s.lan.addr)
	if err != nil {
		log.Printf("host: LAN-Adresse %q unbrauchbar: %v", s.lan.addr, err)
		return
	}
	if s.lan.erledigt == nil {
		s.lan.erledigt = map[string]bool{}
	}
	s.lan.erledigt[key] = true
	log.Printf("host: %s (%s) wird ins LAN umgeleitet: %s", b.name, b.ip, s.lan.addr)
	s.command(fmt.Sprintf("transfer %s %s %s", host, port, b.name))
}

// lanPlayersOf liefert lan_players einer Antwort (resp darf nil sein).
func lanPlayersOf(resp *api.HeartbeatResponse) []string {
	if resp == nil {
		return nil
	}
	return resp.LanPlayers
}
