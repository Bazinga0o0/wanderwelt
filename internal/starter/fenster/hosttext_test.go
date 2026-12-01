package fenster

import (
	"strings"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Die Karte „HOST“ sagt nie „startet die Welt …“ für jemanden, der gerade
// aufhört, und zeigt bei einer Übergabe sofort den neuen Host.
func TestHostText(t *testing.T) {
	ich := &api.Me{ID: "e4d1c7a0b9358f26", Email: "lukas@example.de", MinecraftName: "Lukas"}
	lukas := &api.HostInfo{ID: "e4d1c7a0b9358f26", MinecraftName: "Lukas"}
	mara := &api.HostInfo{ID: "2f6c0a91d4e87b35", MinecraftName: "Mara"}
	z := func(st api.Status, f func(*fensterapi.Zustand)) *fensterapi.Zustand {
		zz := &fensterapi.Zustand{Me: ich, Status: &st}
		if f != nil {
			f(zz)
		}
		return zz
	}
	cases := []struct {
		name      string
		z         *fensterapi.Zustand
		wantName  string
		wantZeile string   // Teilstring
		verboten  []string // darf nicht vorkommen
	}{
		{
			name:      "Host startet noch (nie bereit gewesen)",
			z:         z(api.Status{Host: mara}, nil),
			wantName:  "Mara",
			wantZeile: "startet die Welt …",
		},
		{
			name:      "Server läuft",
			z:         z(api.Status{Host: mara, HostReady: true}, nil),
			wantName:  "Mara",
			wantZeile: "Server läuft",
		},
		{
			name:      "fremder Host beendet gerade (Koordinator meldet es)",
			z:         z(api.Status{Host: mara, HostEnding: true}, nil),
			wantName:  "Mara",
			wantZeile: "beendet gerade und lädt den Stand hoch",
			verboten:  []string{"startet"},
		},
		{
			name: "eigener PC beendet, Koordinator (älter) meldet nur „nicht bereit“",
			z: z(api.Status{Host: lukas}, func(zz *fensterapi.Zustand) {
				zz.Hosting, zz.HostBeendet = true, true
			}),
			wantName:  "Lukas",
			wantZeile: "beendet gerade und lädt den Stand hoch · auf diesem PC",
			verboten:  []string{"startet"},
		},
		{
			name: "eigener PC beendet, Status noch von vorher (bereit)",
			z: z(api.Status{Host: lukas, HostReady: true}, func(zz *fensterapi.Zustand) {
				zz.Hosting, zz.HostBeendet = true, true
			}),
			wantName:  "Lukas",
			wantZeile: "beendet gerade und lädt den Stand hoch",
			verboten:  []string{"Server läuft"},
		},
		{
			name: "eigener PC beendet, aber der Status nennt schon einen anderen Host",
			z: z(api.Status{Host: mara}, func(zz *fensterapi.Zustand) {
				zz.Hosting, zz.HostBeendet = true, true
			}),
			wantName:  "Mara",
			wantZeile: "startet die Welt …", // Mara startet wirklich; das Beenden betrifft sie nicht
		},
		{
			name: "Übergabe läuft: der neue Host steht da, nicht der alte",
			z: z(api.Status{Host: lukas, HostReady: true,
				Handover: &api.HandoverState{State: api.HandoverStarting, To: api.HostInfo{MinecraftName: "Mara"}}},
				func(zz *fensterapi.Zustand) { zz.Hosting = true }),
			wantName:  "Mara",
			wantZeile: "übernimmt",
			verboten:  []string{"startet die Welt", "Server läuft", "Lukas"},
		},
		{
			name: "Übergabe läuft, alter Host beendet schon (fremdes Fenster)",
			z: z(api.Status{Host: mara, HostEnding: true,
				Handover: &api.HandoverState{State: api.HandoverReady, To: api.HostInfo{MinecraftName: "Jonas"}}}, nil),
			wantName:  "Jonas",
			wantZeile: "übernimmt",
			verboten:  []string{"Mara", "startet die Welt"},
		},
		{
			name: "Übergabe ohne Namen des neuen Hosts",
			z: z(api.Status{Host: mara,
				Handover: &api.HandoverState{State: api.HandoverPreparing}}, nil),
			wantName:  "ein Mitspieler",
			wantZeile: "übernimmt",
		},
		{
			name: "gescheiterte Übergabe: der alte Host bleibt Host",
			z: z(api.Status{Host: lukas, HostReady: true,
				Handover: &api.HandoverState{State: api.HandoverFailed, To: api.HostInfo{MinecraftName: "Mara"}}},
				func(zz *fensterapi.Zustand) { zz.Hosting = true }),
			wantName:  "Lukas",
			wantZeile: "Server läuft",
		},
		{
			name:      "Zuschlag nur zum Hochladen",
			z:         z(api.Status{Host: mara, HostUploading: true}, nil),
			wantName:  "Mara",
			wantZeile: "lädt gerade einen Stand hoch",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			name, zeile, _ := hostText(c.z)
			if name != c.wantName || !strings.Contains(zeile, c.wantZeile) {
				t.Fatalf("Karte: %q / %q, erwartet %q / …%q…", name, zeile, c.wantName, c.wantZeile)
			}
			for _, v := range c.verboten {
				if strings.Contains(name+" "+zeile, v) {
					t.Fatalf("Karte %q / %q enthält %q", name, zeile, v)
				}
			}
		})
	}
}
