// Package lanweiter ist der LAN-Weiterleiter des Starters des Hosts.
//
// Spieler im selben Netz wie der Minecraft-Host werden per /transfer auf die
// LAN-Adresse des Hosts umgeleitet. Der Weiterleiter nimmt dort Verbindungen
// auf LAN-IP:25565 an und reicht sie an den lokalen Server (127.0.0.1:25565)
// weiter. Ausgehend wählt er von der Quelladresse 127.0.0.2 aus, damit das
// Server-Log weitergeleitete Verbindungen von direkten (127.0.0.1) und
// Tunnel-Verbindungen unterscheiden kann.
package lanweiter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"time"
)

const (
	// Port ist der Minecraft-Port, auf dem der Weiterleiter im LAN lauscht.
	Port = 25565
	// Quelle ist die lokale Adresse, von der aus zum Server gewählt wird.
	Quelle = "127.0.0.2"
	// Ziel ist der lokale Minecraft-Server.
	Ziel = "127.0.0.1:25565"

	// dialZeitgrenze begrenzt den Verbindungsaufbau zum Server.
	dialZeitgrenze = 5 * time.Second

	// acceptPauseMin/-Max: Pause nach einem Accept-Fehler, verdoppelt bis
	// zum Höchstwert; nach einem erfolgreichen Accept beginnt sie neu.
	acceptPauseMin = 100 * time.Millisecond
	acceptPauseMax = time.Second
	// dialLogAbstand: so selten wird ein Fehler beim Weiterleiten geloggt
	// (ein toter Server soll das Log nicht fluten).
	dialLogAbstand = 10 * time.Second
)

// LanIP liefert die IPv4-Adresse der Standardroute: die Quelladresse, die ein
// UDP-„Dial“ zu einer Dokumentationsadresse wählt (es werden keine Pakete
// gesendet). Ist sie nicht privat (RFC 1918), gibt es einen Fehler; CGNAT
// (100.64.0.0/10) und Tailscale sind damit ausgeschlossen.
func LanIP() (net.IP, error) {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return nil, fmt.Errorf("lanweiter: Standardroute nicht ermittelbar: %w", err)
	}
	defer c.Close()
	a, ok := c.LocalAddr().(*net.UDPAddr)
	if !ok || a.IP.To4() == nil {
		return nil, errors.New("lanweiter: keine IPv4-Adresse der Standardroute")
	}
	ip := a.IP.To4()
	if !ip.IsPrivate() {
		return nil, fmt.Errorf("lanweiter: %s ist keine private LAN-Adresse", ip)
	}
	return ip, nil
}

// Weiterleiter leitet TCP-Verbindungen von einer Listen-Adresse an ein Ziel
// weiter.
type Weiterleiter struct {
	ln     net.Listener
	ziel   string
	quelle net.IP

	mu      sync.Mutex
	conns   map[net.Conn]struct{}
	zu      bool
	wg      sync.WaitGroup
	acceptE chan struct{}
	dialLog time.Time // letzter geloggter Dial-Fehler
	ctx     context.Context
	abbruch context.CancelFunc
}

// Start öffnet den Listener auf listen und leitet jede angenommene Verbindung
// an ziel weiter, ausgehend von der lokalen Adresse quelle. Ein belegter Port
// oder eine ungültige Quelle ergibt einen Fehler.
func Start(listen string, ziel string, quelle string) (*Weiterleiter, error) {
	qip := net.ParseIP(quelle)
	if qip == nil {
		return nil, fmt.Errorf("lanweiter: ungültige Quelladresse %q", quelle)
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return nil, fmt.Errorf("lanweiter: Listener auf %s: %w", listen, err)
	}
	return startMit(ln, ziel, qip), nil
}

// startMit startet den Weiterleiter auf einem fertigen Listener.
func startMit(ln net.Listener, ziel string, quelle net.IP) *Weiterleiter {
	ctx, abbruch := context.WithCancel(context.Background())
	w := &Weiterleiter{
		ln:      ln,
		ziel:    ziel,
		quelle:  quelle,
		conns:   make(map[net.Conn]struct{}),
		acceptE: make(chan struct{}),
		ctx:     ctx,
		abbruch: abbruch,
	}
	go w.annehmen()
	return w
}

// Addr ist die Adresse, auf der der Weiterleiter lauscht.
func (w *Weiterleiter) Addr() string { return w.ln.Addr().String() }

// Close schließt den Listener und alle laufenden Verbindungen und wartet, bis
// alle Durchleitungen beendet sind.
func (w *Weiterleiter) Close() error {
	w.mu.Lock()
	if w.zu {
		w.mu.Unlock()
		return nil
	}
	w.zu = true
	w.abbruch()
	err := w.ln.Close()
	for c := range w.conns {
		c.Close()
	}
	w.mu.Unlock()
	<-w.acceptE
	w.wg.Wait()
	return err
}

func (w *Weiterleiter) annehmen() {
	defer close(w.acceptE)
	pause := acceptPauseMin
	for {
		c, err := w.ln.Accept()
		if err != nil {
			w.mu.Lock()
			zu := w.zu
			w.mu.Unlock()
			if zu {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			// Ein vorübergehender Fehler (z. B. zu viele offene Dateien)
			// darf die LAN-Umleitung nicht für den Rest der Sitzung
			// beenden: kurz warten, dann weiter annehmen.
			log.Printf("LAN: Annehmen fehlgeschlagen, versuche es erneut: %v", err)
			select {
			case <-time.After(pause):
			case <-w.ctx.Done():
				return
			}
			pause = min(pause*2, acceptPauseMax)
			continue
		}
		pause = acceptPauseMin
		if !w.merken(c) {
			c.Close()
			return
		}
		w.wg.Add(1)
		go w.durchleiten(c)
	}
}

// merken nimmt eine Verbindung in die Menge auf; false, wenn schon geschlossen.
func (w *Weiterleiter) merken(c net.Conn) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.zu {
		return false
	}
	w.conns[c] = struct{}{}
	return true
}

func (w *Weiterleiter) vergessen(c net.Conn) {
	w.mu.Lock()
	delete(w.conns, c)
	w.mu.Unlock()
	c.Close()
}

func (w *Weiterleiter) durchleiten(client net.Conn) {
	defer w.wg.Done()
	defer w.vergessen(client)

	d := net.Dialer{
		LocalAddr: &net.TCPAddr{IP: w.quelle},
		Timeout:   dialZeitgrenze,
	}
	server, err := d.DialContext(w.ctx, "tcp", w.ziel)
	if err != nil {
		w.dialFehler(err)
		return
	}
	if !w.merken(server) {
		server.Close()
		return
	}
	defer w.vergessen(server)

	fertig := make(chan struct{}, 2)
	kopieren := func(nach, von net.Conn) {
		_, err := io.Copy(nach, von)
		if tc, ok := nach.(*net.TCPConn); ok && err == nil {
			// Half-Close: die Gegenseite sieht EOF, die andere Richtung läuft weiter.
			tc.CloseWrite()
		} else {
			// Fehler (z. B. Reset): beide Seiten beenden, nichts hängt halb offen.
			nach.Close()
			von.Close()
		}
		fertig <- struct{}{}
	}
	go kopieren(server, client)
	go kopieren(client, server)
	<-fertig
	<-fertig
}

// dialFehler loggt einen Fehler beim Weiterleiten, höchstens alle
// dialLogAbstand (und nicht, wenn der Weiterleiter gerade schließt).
func (w *Weiterleiter) dialFehler(err error) {
	w.mu.Lock()
	jetzt := time.Now()
	loggen := !w.zu && (w.dialLog.IsZero() || jetzt.Sub(w.dialLog) >= dialLogAbstand)
	if loggen {
		w.dialLog = jetzt
	}
	w.mu.Unlock()
	if loggen {
		log.Printf("LAN: Weiterleiten an %s: %v", w.ziel, err)
	}
}
