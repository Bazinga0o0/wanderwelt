package server

import (
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// lanReachTTL: so lange gilt die Meldung „im selben Netz wie der Host“; der
// Starter meldet sich, solange er das Spiel offen hat, öfter.
const lanReachTTL = 10 * time.Minute

// lanState ist der LAN-Stand des laufenden Zuschlags (nur im Speicher): die
// Adresse des Servers im lokalen Netz des Hosts, die öffentliche Adresse des
// Hosts und welche Spieler sich aus demselben Netz gemeldet haben. Mit einem
// neuen Zuschlag beginnt alles von vorn.
type lanState struct {
	mu      sync.Mutex
	leaseID int64
	hostIP  net.IP
	addr    string               // „IP:Port“ im LAN des Hosts; "": keine
	reach   map[string]time.Time // Minecraft-Name → Zeit der letzten Meldung
}

// clientIP ist die öffentliche Adresse des Anfragenden. Kommt die Anfrage
// über Loopback (von tunneld), gilt der letzte Eintrag von X-Forwarded-For
// (den hängt tunneld selbst an; vorangehende kann der Client erfinden), und
// nur, wenn es genau eine Headerzeile gibt; sonst die Gegenstelle. nil, wenn
// nichts lesbar ist – und auch, wenn das Ergebnis Loopback oder unspezifiziert
// ist: Das ist keine öffentliche Adresse, und zwei solche Anfragen dürfen nie
// als „dasselbe Netz“ gelten (fail-closed).
func clientIP(r *http.Request) net.IP {
	var ip net.IP
	if fromLoopback(r) {
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) == 1 {
			parts := strings.Split(xff[0], ",")
			ip = net.ParseIP(strings.TrimSpace(parts[len(parts)-1]))
		}
	}
	if ip == nil {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return nil
		}
		ip = net.ParseIP(host)
	}
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() {
		return nil
	}
	return ip
}

// sameNetwork meldet, ob a und b aus demselben Heimnetz kommen: bei IPv4 die
// gleiche öffentliche Adresse, bei IPv6 das gleiche /64-Präfix. Verschiedene
// Familien und fehlende Adressen sind nie dasselbe Netz.
func sameNetwork(a, b net.IP) bool {
	if a == nil || b == nil {
		return false
	}
	a4, b4 := a.To4(), b.To4()
	switch {
	case a4 != nil && b4 != nil:
		return a4.Equal(b4)
	case a4 != nil || b4 != nil:
		return false
	}
	a6, b6 := a.To16(), b.To16()
	return a6 != nil && b6 != nil && slices.Equal(a6[:8], b6[:8])
}

// lanAdresseGueltig prüft „IP:Port“ (Port 1–65535, Adresse eine IP).
func lanAdresseGueltig(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || net.ParseIP(host) == nil {
		return false
	}
	n, ok := parseDigits(port)
	return ok && n >= 1 && n <= 65535
}

// lanBeat nimmt das Lebenszeichen des Hosts auf (nur der Host-Zweig): merkt
// seine öffentliche Adresse und die LAN-Adresse (leer oder ungültig löscht
// sie) und gibt die frisch gemeldeten Spieler zurück. Ein anderer Zuschlag
// vergisst die Meldungen des vorigen.
func (s *Server) lanBeat(leaseID int64, hostIP net.IP, addr string) []string {
	if !lanAdresseGueltig(addr) {
		addr = ""
	}
	s.lan.mu.Lock()
	defer s.lan.mu.Unlock()
	if s.lan.leaseID != leaseID {
		s.lan.leaseID, s.lan.reach = leaseID, nil
	}
	s.lan.hostIP, s.lan.addr = hostIP, addr
	now := s.now()
	var names []string
	for name, t := range s.lan.reach {
		if now.Sub(t) > lanReachTTL {
			delete(s.lan.reach, name)
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// lanAddressFor ist die LAN-Adresse des Hosts, wenn der Anfragende im selben
// Netz sitzt; sonst "".
func (s *Server) lanAddressFor(r *http.Request) string {
	_, cur, ok := s.lm.Current()
	if !ok {
		return ""
	}
	ip := clientIP(r)
	s.lan.mu.Lock()
	defer s.lan.mu.Unlock()
	return s.lanAddressForLocked(cur, ip)
}

// lanAddressForLocked ist lanAddressFor für den Zuschlag cur und die Adresse
// ip des Anfragenden; s.lan.mu muss gehalten werden.
func (s *Server) lanAddressForLocked(cur int64, ip net.IP) string {
	if s.lan.leaseID != cur || s.lan.addr == "" || !sameNetwork(ip, s.lan.hostIP) {
		return ""
	}
	return s.lan.addr
}

// handleLanReachable (POST /v1/lan/reachable, ohne Körper): Der Starter des
// Anfragenden meldet, dass er im selben Netz wie der Host sitzt. 400 ohne
// Minecraft-Namen; 409, wenn der Host keine LAN-Adresse hat oder der
// Anfragende nicht im selben Netz sitzt.
func (s *Server) handleLanReachable(w http.ResponseWriter, r *http.Request) {
	m, ok := s.member(identityOf(r).member.Email)
	if !ok || m.Minecraft == "" {
		writeError(w, http.StatusBadRequest, "kein Minecraft-Name hinterlegt")
		return
	}
	_, cur, ok := s.lm.Current()
	if !ok {
		writeError(w, http.StatusConflict, "nicht im selben Netz wie der Host")
		return
	}
	ip := clientIP(r)
	// Prüfung und Eintrag in einer Sektion: Ein Zuschlagswechsel dazwischen
	// ließe sonst eine Meldung für den alten Zuschlag im neuen stehen.
	s.lan.mu.Lock()
	defer s.lan.mu.Unlock()
	if s.lanAddressForLocked(cur, ip) == "" {
		writeError(w, http.StatusConflict, "nicht im selben Netz wie der Host")
		return
	}
	if s.lan.reach == nil {
		s.lan.reach = map[string]time.Time{}
	}
	s.lan.reach[m.Minecraft] = s.now()
	w.WriteHeader(http.StatusNoContent)
}
