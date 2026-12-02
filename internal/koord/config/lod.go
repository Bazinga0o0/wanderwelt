package config

import (
	"fmt"
	"strings"
)

// Standardwerte und Grenzen des Abschnitts lod.
const (
	LodStandardCacheMax = int64(2) << 30 // 2 GiB
	// LodCacheName ist der Standardordner des Caches unter data_dir.
	LodCacheName = "lod-cache"

	lodMinCacheMax = int64(64) << 20 // 64 MiB: darunter passt keine große Region
	lodMaxCacheMax = int64(1) << 40  // 1 TiB

	// LodStandardMaxGleichzeitig und LodStandardMaxJeKonto: gleichzeitige
	// Regionsantworten gesamt und je Konto (gleich den Standardwerten des
	// Dienstes, lod.StandardMaxGesamt/StandardMaxJeKonto; hier nicht importiert).
	LodStandardMaxGleichzeitig = 8
	LodStandardMaxJeKonto      = 3
	// LodMaxGrenze: größter erlaubter Wert beider Grenzen.
	LodMaxGrenze = 64
)

// Lod ist die Konfiguration des LOD-Dienstes (Abschnitt lod; lodsync, Chunks
// für ferne LODs). Ohne Abschnitt oder ohne aktiv: true bleibt der Dienst aus,
// die Endpunkte /v1/lod/… antworten 404.
type Lod struct {
	// Aktiv schaltet den Dienst ein. CacheDir: absoluter Pfad des Ordners für
	// zusammengesetzte Regionsdateien; leer: data_dir/lod-cache. CacheMax:
	// höchste Größe des Caches in Bytes.
	Aktiv    bool   `yaml:"-"`
	CacheDir string `yaml:"-"`
	CacheMax int64  `yaml:"-"`
	// MaxGleichzeitig und MaxJeKonto: höchstens so viele Regionsantworten
	// gleichzeitig, gesamt und je Konto (darüber antwortet der Dienst 429).
	MaxGleichzeitig int `yaml:"-"`
	MaxJeKonto      int `yaml:"-"`
}

// rawLod ist die Datei-Form.
type rawLod struct {
	Aktiv    bool   `yaml:"aktiv"`
	CacheDir string `yaml:"cache_dir"`
	// CacheMax: Größe wie storage_budget ("2GiB", "512MiB" oder reine Bytes).
	CacheMax string `yaml:"cache_max"`
	// MaxGleichzeitig und MaxJeKonto: Zeiger, damit ein ausdrückliches 0 als
	// Fehler erkannt wird (fehlt der Schlüssel, gilt der Standard).
	MaxGleichzeitig *int `yaml:"max_gleichzeitig"`
	MaxJeKonto      *int `yaml:"max_je_konto"`
}

// parseLod prüft den Abschnitt und setzt Standardwerte. Ohne Abschnitt (nil)
// ist der Dienst aus. Fehler nennen den Schlüssel.
func parseLod(r *rawLod) (Lod, error) {
	l := Lod{CacheMax: LodStandardCacheMax, MaxGleichzeitig: LodStandardMaxGleichzeitig, MaxJeKonto: LodStandardMaxJeKonto}
	if r == nil {
		return l, nil
	}
	l.Aktiv = r.Aktiv
	if dir := strings.TrimSpace(r.CacheDir); dir != "" {
		if err := checkAbsPath(dir); err != nil {
			return Lod{}, fmt.Errorf("lod.cache_dir: %w", err)
		}
		l.CacheDir = dir
	}
	if s := strings.TrimSpace(r.CacheMax); s != "" {
		n, err := parseSize(s)
		if err != nil {
			return Lod{}, fmt.Errorf("lod.cache_max: %w", err)
		}
		if n < lodMinCacheMax || n > lodMaxCacheMax {
			return Lod{}, fmt.Errorf("lod.cache_max: %q liegt außerhalb von 64MiB–1TiB", s)
		}
		l.CacheMax = n
	}
	if r.MaxGleichzeitig != nil {
		n := *r.MaxGleichzeitig
		if n < 1 || n > LodMaxGrenze {
			return Lod{}, fmt.Errorf("lod.max_gleichzeitig: %d liegt außerhalb von 1–%d", n, LodMaxGrenze)
		}
		l.MaxGleichzeitig = n
		// Nur die Gesamtgrenze gesetzt: je Konto nie mehr als gesamt.
		l.MaxJeKonto = min(l.MaxJeKonto, n)
	}
	if r.MaxJeKonto != nil {
		n := *r.MaxJeKonto
		if n < 1 || n > LodMaxGrenze {
			return Lod{}, fmt.Errorf("lod.max_je_konto: %d liegt außerhalb von 1–%d", n, LodMaxGrenze)
		}
		l.MaxJeKonto = n
	}
	if l.MaxJeKonto > l.MaxGleichzeitig {
		return Lod{}, fmt.Errorf("lod.max_je_konto: %d ist größer als lod.max_gleichzeitig (%d)", l.MaxJeKonto, l.MaxGleichzeitig)
	}
	return l, nil
}
