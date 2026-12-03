package lanweiter

import (
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// wackelListener liefert die ersten n Accept-Aufrufe einen Fehler (kein
// Timeout), danach arbeitet er wie der echte Listener.
type wackelListener struct {
	net.Listener
	n atomic.Int32
}

func (l *wackelListener) Accept() (net.Conn, error) {
	if l.n.Add(-1) >= 0 {
		return nil, errors.New("vorübergehender Accept-Fehler")
	}
	return l.Listener.Accept()
}

// zielListener öffnet einen Ziel-Server auf 127.0.0.1 mit zufälligem Port.
func zielListener(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Ziel-Listener: %v", err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func TestWeiterleiterQuelle(t *testing.T) {
	ziel := zielListener(t)
	remote := make(chan net.Addr, 1)
	fehler := make(chan error, 1)
	go func() {
		c, err := ziel.Accept()
		if err != nil {
			fehler <- err
			return
		}
		defer c.Close()
		remote <- c.RemoteAddr()
		buf := make([]byte, len("hallo"))
		if _, err := io.ReadFull(c, buf); err != nil {
			fehler <- err
			return
		}
		if string(buf) != "hallo" {
			fehler <- io.ErrUnexpectedEOF
			return
		}
		_, err = c.Write([]byte("zurück"))
		fehler <- err
	}()

	w, err := Start("127.0.0.1:0", ziel.Addr().String(), "127.0.0.2")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer w.Close()

	c, err := net.Dial("tcp", w.Addr())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte("hallo")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	buf := make([]byte, len("zurück"))
	if _, err := io.ReadFull(c, buf); err != nil {
		t.Fatalf("Antwort lesen: %v", err)
	}
	if string(buf) != "zurück" {
		t.Fatalf("Antwort = %q, erwartet %q", buf, "zurück")
	}
	if err := <-fehler; err != nil {
		t.Fatalf("Ziel: %v", err)
	}
	select {
	case a := <-remote:
		ip := a.(*net.TCPAddr).IP
		if !ip.Equal(net.ParseIP("127.0.0.2")) {
			t.Fatalf("RemoteAddr am Ziel = %v, erwartet 127.0.0.2", ip)
		}
	default:
		t.Fatal("RemoteAddr am Ziel fehlt")
	}
}

func TestWeiterleiterClose(t *testing.T) {
	ziel := zielListener(t)
	go func() {
		for {
			c, err := ziel.Accept()
			if err != nil {
				return
			}
			go io.Copy(io.Discard, c) // hält die Verbindung offen
		}
	}()

	w, err := Start("127.0.0.1:0", ziel.Addr().String(), "127.0.0.2")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	addr := w.Addr()

	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()
	// Durchleitung sicher aufgebaut: Schreiben geht, Verbindung steht.
	if _, err := c.Write([]byte("x")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	time.Sleep(100 * time.Millisecond)

	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if c2, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		c2.Close()
		t.Fatal("Dial nach Close hätte scheitern müssen")
	}

	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err = c.Read(make([]byte, 1))
	if err != io.EOF {
		// Auf Windows kann statt EOF ein Reset kommen; ein Timeout ist ein Fehler.
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			t.Fatalf("Durchleitung endete nicht binnen 2 s: %v", err)
		}
		if err == nil {
			t.Fatal("unerwartet Daten gelesen")
		}
	}
}

func TestWeiterleiterPortBelegt(t *testing.T) {
	belegt, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer belegt.Close()
	w, err := Start(belegt.Addr().String(), "127.0.0.1:1", "127.0.0.2")
	if err == nil {
		w.Close()
		t.Fatal("Start auf belegtem Port hätte scheitern müssen")
	}
}

func TestLanIP(t *testing.T) {
	ip, err := LanIP()
	if err != nil {
		t.Skipf("keine private Standardroute: %v", err)
	}
	if ip.To4() == nil || !ip.IsPrivate() {
		t.Fatalf("LanIP = %v, erwartet private IPv4", ip)
	}
}

// Ein Accept-Fehler (z. B. zu viele offene Dateien) beendet den Weiterleiter
// nicht: Er pausiert kurz und nimmt weiter an.
func TestWeiterleiterAcceptFehlerNimmtWeiterAn(t *testing.T) {
	ziel := zielListener(t)
	echt, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	wl := &wackelListener{Listener: echt}
	wl.n.Store(2)
	w := startMit(wl, ziel.Addr().String(), net.ParseIP("127.0.0.1"))
	t.Cleanup(func() { w.Close() })

	angenommen := make(chan struct{})
	go func() {
		if c, err := ziel.Accept(); err == nil {
			c.Close()
			close(angenommen)
		}
	}()
	c, err := net.Dial("tcp", w.Addr())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()
	select {
	case <-angenommen:
	case <-time.After(5 * time.Second):
		t.Fatal("Verbindung nach Accept-Fehlern nicht durchgeleitet")
	}
}

// Nach Close endet die Accept-Schleife auch dann, wenn sie gerade in der
// Pause nach einem Fehler steht.
func TestWeiterleiterCloseWaehrendAcceptPause(t *testing.T) {
	echt, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	wl := &wackelListener{Listener: echt}
	wl.n.Store(1 << 30) // dauerhaft kaputt
	w := startMit(wl, "127.0.0.1:1", net.ParseIP("127.0.0.1"))
	time.Sleep(150 * time.Millisecond) // einige Fehler und Pausen
	fertig := make(chan struct{})
	go func() { w.Close(); close(fertig) }()
	select {
	case <-fertig:
	case <-time.After(3 * time.Second):
		t.Fatal("Close hängt in der Accept-Pause")
	}
}
