package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ladeLod(t *testing.T, lod string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "k.yaml")
	y := baseConfig + "auth: {mode: tunneld}\nmembers: [{email: a@x.de, minecraft: A}]\n" + lod
	if err := os.WriteFile(path, []byte(y), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

// Ohne Abschnitt, leer oder ohne aktiv: true bleibt der Dienst aus.
func TestLodStandardAus(t *testing.T) {
	for name, y := range map[string]string{"ohne Abschnitt": "", "leer": "lod: {}\n", "null": "lod:\n",
		"aktiv false": "lod: {aktiv: false, cache_max: 1GiB}\n", "nur Pfad": "lod: {cache_dir: /var/lib/x}\n"} {
		c, err := ladeLod(t, y)
		if err != nil || c.Lod.Aktiv {
			t.Errorf("%s: %+v %v (Standard: aus)", name, c.Lod, err)
		}
	}
}

func TestLodWerte(t *testing.T) {
	c, err := ladeLod(t, "lod: {aktiv: true}\n")
	if err != nil || !c.Lod.Aktiv || c.Lod.CacheDir != "" || c.Lod.CacheMax != 2<<30 {
		t.Fatalf("Standardwerte: %+v %v", c.Lod, err)
	}
	c, err = ladeLod(t, "lod:\n  aktiv: true\n  cache_dir: /var/cache/wanderwelt-lod\n  cache_max: 512MiB\n")
	if err != nil || c.Lod.CacheDir != "/var/cache/wanderwelt-lod" || c.Lod.CacheMax != 512<<20 {
		t.Fatalf("Werte: %+v %v", c.Lod, err)
	}
}

func TestLodPruefung(t *testing.T) {
	for y, want := range map[string]string{
		"lod: {aktiv: true, cache_dir: relativ/pfad}\n": "lod.cache_dir",
		"lod: {aktiv: true, cache_dir: /a/../b}\n":      "lod.cache_dir",
		"lod: {aktiv: true, cache_max: 10MiB}\n":        "lod.cache_max",
		"lod: {aktiv: true, cache_max: 2TiB}\n":         "lod.cache_max",
		"lod: {aktiv: true, cache_max: viel}\n":         "lod.cache_max",
		"lod: {aktiv: true, unbekannt: 1}\n":            "unbekannt",
		"lod: {aktiv: true, max_gleichzeitig: 0}\n": "lod.max_gleichzeitig",
		"lod: {aktiv: true, max_gleichzeitig: 65}\n": "lod.max_gleichzeitig",
		"lod: {aktiv: true, max_gleichzeitig: -1}\n": "lod.max_gleichzeitig",
		"lod: {aktiv: true, max_gleichzeitig: viel}\n": "unmarshal",
		"lod: {aktiv: true, max_je_konto: 0}\n": "lod.max_je_konto",
		"lod: {aktiv: true, max_je_konto: 65}\n": "lod.max_je_konto",
		"lod: {aktiv: true, max_gleichzeitig: 4, max_je_konto: 5}\n": "größer als lod.max_gleichzeitig",
		"lod: {aktiv: true, max_je_konto: 9}\n": "größer als lod.max_gleichzeitig",
	} {
		if _, err := ladeLod(t, y); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, erwartet Fehler mit %q", y, err, want)
		}
	}
}

func TestLodGrenzen(t *testing.T) {
	// Standard: 8 gesamt, 3 je Konto.
	c, err := ladeLod(t, "lod: {aktiv: true}\n")
	if err != nil || c.Lod.MaxGleichzeitig != 8 || c.Lod.MaxJeKonto != 3 {
		t.Fatalf("Standard: %+v %v", c.Lod, err)
	}
	for y, want := range map[string][2]int{
		"lod: {aktiv: true, max_gleichzeitig: 16, max_je_konto: 4}\n": {16, 4},
		"lod: {aktiv: true, max_gleichzeitig: 64, max_je_konto: 64}\n": {64, 64},
		"lod: {aktiv: true, max_gleichzeitig: 1, max_je_konto: 1}\n":   {1, 1},
		"lod: {aktiv: true, max_je_konto: 8}\n":                        {8, 8},
		// nur gesamt gesetzt: je Konto folgt, wenn der Standard sonst darueber laege
		"lod: {aktiv: true, max_gleichzeitig: 2}\n":  {2, 2},
		"lod: {aktiv: true, max_gleichzeitig: 20}\n": {20, 3},
	} {
		c, err := ladeLod(t, y)
		if err != nil || c.Lod.MaxGleichzeitig != want[0] || c.Lod.MaxJeKonto != want[1] {
			t.Errorf("%q: %+v %v, erwartet %v", y, c.Lod, err, want)
		}
	}
}
