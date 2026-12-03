package winsys

import (
	"testing"
	"time"
)

func TestFirewallFragen(t *testing.T) {
	jetzt := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	tag := 24 * time.Hour
	cases := []struct {
		name      string
		abgelehnt time.Time
		want      bool
	}{
		{"nie abgelehnt", time.Time{}, true},
		{"vor 29 Tagen", jetzt.Add(-29 * tag), false},
		{"vor 31 Tagen", jetzt.Add(-31 * tag), true},
		{"gerade eben", jetzt, false},
	}
	for _, c := range cases {
		if got := firewallFragen(jetzt, c.abgelehnt); got != c.want {
			t.Errorf("%s: firewallFragen = %v, will %v", c.name, got, c.want)
		}
	}
}
