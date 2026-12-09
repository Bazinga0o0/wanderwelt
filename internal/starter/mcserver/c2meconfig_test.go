package mcserver

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

func TestApplyC2MEConfig(t *testing.T) {
	const stand = "version = 3\n# Kommentar\nglobalExecutorParallelism = \"default\"\n[fixes]\n\tdisableLoggingShutdownHook = \"default\"\n"
	cases := []struct {
		name     string
		alt      string // "" = Datei fehlt
		prof     api.Profile
		erwartet string // "" = Datei unverändert (bzw. fehlt weiter)
	}{
		{"fehlt", "", api.Profile{C2ME: true, C2METhreads: 4}, "version = 3\nglobalExecutorParallelism = 4\n"},
		{"ersetzt", stand, api.Profile{C2ME: true, C2METhreads: 6},
			"version = 3\n# Kommentar\nglobalExecutorParallelism = 6\n[fixes]\n\tdisableLoggingShutdownHook = \"default\"\n"},
		{"crlf", strings.ReplaceAll(stand, "\n", "\r\n"), api.Profile{C2ME: true, C2METhreads: 2},
			"version = 3\r\n# Kommentar\r\nglobalExecutorParallelism = 2\r\n[fixes]\r\n\tdisableLoggingShutdownHook = \"default\"\r\n"},
		{"einfuegen vor Tabelle", "version = 3\n[fixes]\n\tglobalExecutorParallelism = 9\n", api.Profile{C2ME: true, C2METhreads: 3},
			"version = 3\nglobalExecutorParallelism = 3\n[fixes]\n\tglobalExecutorParallelism = 9\n"},
		{"einfuegen crlf", "version = 3\r\n[fixes]\r\n", api.Profile{C2ME: true, C2METhreads: 3},
			"version = 3\r\nglobalExecutorParallelism = 3\r\n[fixes]\r\n"},
		{"andere Fassung", "version = 2\nglobalExecutorParallelism = 8\n", api.Profile{C2ME: true, C2METhreads: 5},
			"version = 3\nglobalExecutorParallelism = 5\n"},
		{"ohne Threads", stand, api.Profile{C2ME: true}, ""},
		{"C2ME aus", stand, api.Profile{C2ME: false, C2METhreads: 4}, ""},
		{"C2ME aus, fehlt", "", api.Profile{C2METhreads: 4}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "config", "c2me.toml")
			if c.alt != "" {
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(c.alt), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := applyC2MEConfig(dir, c.prof); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(p)
			want := c.erwartet
			if want == "" {
				want = c.alt
			}
			if want == "" {
				if !os.IsNotExist(err) {
					t.Fatalf("Datei angelegt: %q", got)
				}
				return
			}
			if err != nil || string(got) != want {
				t.Fatalf("c2me.toml = %q (%v), erwartet %q", got, err, want)
			}
			// Zweiter Lauf ändert nichts mehr.
			if err := applyC2MEConfig(dir, c.prof); err != nil {
				t.Fatal(err)
			}
			if again, _ := os.ReadFile(p); string(again) != want {
				t.Fatalf("zweiter Lauf: %q", again)
			}
		})
	}
}

// Aikars Werte für große Heaps ab 12 GB, sonst die normalen; nie Xms = Xmx
// oder AlwaysPreTouch.
func TestG1Flags(t *testing.T) {
	for _, c := range []struct {
		xmx  int
		muss []string
	}{
		{12*1024 - 1, []string{"-XX:G1NewSizePercent=30", "-XX:G1HeapRegionSize=8M", "-XX:InitiatingHeapOccupancyPercent=15"}},
		{12 * 1024, []string{"-XX:G1NewSizePercent=40", "-XX:G1MaxNewSizePercent=50", "-XX:G1HeapRegionSize=16M", "-XX:G1ReservePercent=15", "-XX:InitiatingHeapOccupancyPercent=20"}},
	} {
		f := g1Flags(c.xmx)
		for _, m := range c.muss {
			if !slices.Contains(f, m) {
				t.Errorf("g1Flags(%d) ohne %s: %q", c.xmx, m, f)
			}
		}
		for _, x := range f {
			if strings.Contains(x, "AlwaysPreTouch") || strings.HasPrefix(x, "-Xms") {
				t.Errorf("g1Flags(%d) enthält %s", c.xmx, x)
			}
		}
	}
}
