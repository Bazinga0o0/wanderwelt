package app

import (
	"fmt"
	"io"
	"net"
	"strconv"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/lanweiter"
)

// lanWeiterleiterStarten ist host.Deps.LanWeiterleiter: Es öffnet den
// LAN-Weiterleiter auf <LAN-IP>:25565 → 127.0.0.1:25565 (ausgehend von
// 127.0.0.2, damit der Server Mitspieler im LAN von Verbindungen über den
// Tunnel unterscheiden kann). Gibt es keine LAN-IP oder ist der Port
// belegt, ist es ein Fehler: Die Sitzung hostet dann ohne LAN-Umleitung.
func lanWeiterleiterStarten() (string, io.Closer, error) {
	ip, err := lanweiter.LanIP()
	if err != nil {
		return "", nil, fmt.Errorf("keine LAN-Adresse: %w", err)
	}
	w, err := lanweiter.Start(net.JoinHostPort(ip.String(), strconv.Itoa(lanweiter.Port)), lanweiter.Ziel, lanweiter.Quelle)
	if err != nil {
		return "", nil, err
	}
	return w.Addr(), w, nil
}
