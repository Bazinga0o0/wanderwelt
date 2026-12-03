package client

import (
	"context"
	"errors"
	"net"
	"testing"
)

func TestErstIPv4(t *testing.T) {
	var netze []string
	fehlerBei := ""
	dial := func(_ context.Context, network, _ string) (net.Conn, error) {
		netze = append(netze, network)
		if network == fehlerBei {
			return nil, errors.New("nicht erreichbar")
		}
		return nil, nil
	}
	d := erstIPv4(dial)

	if _, err := d(context.Background(), "tcp", "koord:443"); err != nil || len(netze) != 1 || netze[0] != "tcp4" {
		t.Fatalf("erst IPv4 erwartet, bekam %v (%v)", netze, err)
	}
	netze, fehlerBei = nil, "tcp4"
	if _, err := d(context.Background(), "tcp", "koord:443"); err != nil || len(netze) != 2 || netze[1] != "tcp" {
		t.Fatalf("Rückfall auf tcp erwartet, bekam %v (%v)", netze, err)
	}
	netze, fehlerBei = nil, ""
	if _, _ = d(context.Background(), "tcp6", "koord:443"); len(netze) != 1 || netze[0] != "tcp6" {
		t.Fatalf("tcp6 unverändert erwartet, bekam %v", netze)
	}
}
