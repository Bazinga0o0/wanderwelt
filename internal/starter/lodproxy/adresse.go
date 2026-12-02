package lodproxy

import (
	"net"
	"strconv"
	"strings"
)

// standardPort ist der Minecraft-Standardport (fehlt er in einer Adresse).
const standardPort = 25565

// maxAdresse: längere Serveradressen sind keine (Minecraft: Host höchstens
// 255 Zeichen).
const maxAdresse = 300

// normAdresse macht aus "Host", "Host:Port", "[v6]" oder "[v6]:Port" den
// Schlüssel "host:port" (Host klein, ohne Punkt am Ende, Port ohne Angabe
// 25565). ok false: nicht lesbar (leer, Steuerzeichen, Pfad- oder
// Benutzerteile, Port außerhalb 1 bis 65535). Der Schlüssel ist nur zum
// Vergleichen gedacht.
func normAdresse(roh string) (key string, ok bool) {
	s := strings.ToLower(strings.TrimSpace(roh))
	if s == "" || len(s) > maxAdresse {
		return "", false
	}
	for _, r := range s {
		if r <= ' ' || r == 0x7f || r == '/' || r == '\\' || r == '@' || r == '?' || r == '#' {
			return "", false
		}
	}
	host, port := s, ""
	switch {
	case strings.HasPrefix(s, "["):
		h, p, err := net.SplitHostPort(s)
		if err != nil {
			// "[v6]" ohne Port
			if strings.HasSuffix(s, "]") && len(s) > 2 {
				h, p = s[1:len(s)-1], ""
			} else {
				return "", false
			}
		}
		host, port = h, p
	case strings.Count(s, ":") == 1:
		i := strings.IndexByte(s, ':')
		host, port = s[:i], s[i+1:]
	}
	host = strings.TrimRight(host, ".")
	if host == "" {
		return "", false
	}
	n := standardPort
	if port != "" {
		if len(port) > 5 {
			return "", false
		}
		v, err := strconv.Atoi(port)
		if err != nil || v < 1 || v > 65535 {
			return "", false
		}
		for _, c := range port {
			if c < '0' || c > '9' {
				return "", false
			}
		}
		n = v
	} else if strings.HasSuffix(s, ":") {
		return "", false
	}
	return net.JoinHostPort(host, strconv.Itoa(n)), true
}
