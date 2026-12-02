package modlib

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// Echt-Test (klein): lädt die Mods des eingebauten Rückfall-Katalogs wirklich
// von cdn.modrinth.com (hash-geprüft) in einen Scratch-Mods-Ordner, nie in ein
// echtes Profil. Nur mit WANDERWELT_ECHTTEST=1.
//
//	WANDERWELT_ECHTTEST=1 go test -run TestEchtModrinth -v ./internal/starter/modlib
//
// WANDERWELT_ECHTTEST_ORDNER: der Scratch-Mods-Ordner (Standard: Temp-Ordner des
// Tests); er darf nicht zu einem echten Launcher gehören (.minecraft, ModrinthApp,
// LabyMod, PrismLauncher …). WANDERWELT_ECHTTEST_BEHALTEN=1: nur Fabric API, Sodium
// und Distant Horizons installieren und liegen lassen (für den Dev-Client).
func TestEchtModrinth(t *testing.T) {
	if os.Getenv("WANDERWELT_ECHTTEST") != "1" {
		t.Skip("Echt-Test: WANDERWELT_ECHTTEST=1 setzen")
	}
	dir := os.Getenv("WANDERWELT_ECHTTEST_ORDNER")
	if dir == "" {
		dir = filepath.Join(t.TempDir(), "mods")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, verboten := range []string{".minecraft", "modrinthapp", "labymod", "prismlauncher", "multimc", "curseforge", "atlauncher", "\\profiles\\"} {
		if strings.Contains(strings.ToLower(dir), verboten) {
			t.Fatalf("%s sieht nach einem echten Launcher-Ordner aus (%s): der Echt-Test schreibt nur in Scratch-Ordner", dir, verboten)
		}
	}
	behalten := os.Getenv("WANDERWELT_ECHTTEST_BEHALTEN") == "1"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 && !behalten {
		t.Fatalf("%s ist nicht leer", dir)
	}
	t.Logf("Scratch-Mods-Ordner: %s", dir)

	katalog, err := Rueckfall()
	if err != nil {
		t.Fatal(err)
	}
	var downloads atomic.Int64
	echt := StandardHoler(nil, nil)
	v := NeuerVerwalter(HolerFunc(func(ctx context.Context, m api.ClientMod) (io.ReadCloser, int64, error) {
		downloads.Add(1)
		t.Logf("  Download: %s %s", m.Name, m.URL)
		return echt.Hole(ctx, m)
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	bed := Bedingungen{Unbekannt: true} // wie auf einem PC ohne Grafikkarten-Erkennung: wählbar
	schritt := func(name string, ausw Auswahl, kat []api.ClientMod) (*Plan, *Ergebnis) {
		t.Helper()
		t0 := time.Now()
		p, err := v.Planen(ctx, dir, "26.2", kat, bed, ausw)
		if err != nil {
			t.Fatalf("%s: Planen: %v", name, err)
		}
		t.Logf("== %s: Plan (%d Aktionen, %.1f MB Download)", name, len(p.Aktionen), float64(p.Datenmenge)/1e6)
		for _, a := range p.Aktionen {
			t.Logf("   %-13s %-16s %s %s", a.Art, a.ID, a.Von, a.Datei)
		}
		for _, k := range p.Konflikte {
			t.Logf("   Konflikt %s: %s", k.ID, k.Text)
		}
		res, err := v.Anwenden(ctx, dir, "26.2", kat, bed, ausw, p.Signatur, nil)
		if err != nil {
			t.Fatalf("%s: Anwenden: %v", name, err)
		}
		for _, a := range res.Aktionen {
			t.Logf("   -> %-13s %-16s ok=%v gesperrt=%v %s", a.Aktion.Art, a.Aktion.ID, a.Ok, a.Gesperrt, a.Text)
			if !a.Ok {
				t.Errorf("%s: %s %s: %s", name, a.Aktion.Art, a.Aktion.ID, a.Text)
			}
		}
		t.Logf("   (%.1f s)", time.Since(t0).Seconds())
		return p, res
	}
	scan := func(name string, kat []api.ClientMod) *Zustand {
		t.Helper()
		z, err := v.Lesen(ctx, dir, "26.2", kat)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("== Scan nach %q:", name)
		for _, e := range z.Eintraege {
			t.Logf("   %-16s %-17s an=%-5v v=%-14s %s", e.ID, e.Status, e.An, e.Version, e.Datei)
		}
		return z
	}
	zeige := func(titel string) {
		t.Logf("== Ordner %s:", titel)
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			fi, _ := e.Info()
			t.Logf("   %8d  %s", fi.Size(), e.Name())
		}
	}

	scan("leer", katalog)
	if behalten {
		schritt("installieren (Fabric API, Sodium, Distant Horizons)", Auswahl{Gewaehlt: []string{"sodium", "distanthorizons"}}, katalog)
		z := scan("installieren", katalog)
		for _, id := range []string{"fabric-api", "sodium", "distanthorizons"} {
			if e := z.von(id); e.Status != StatusEigen || !e.An {
				t.Errorf("%s: %+v", id, e)
			}
		}
		zeige("(bleibt liegen)")
		return
	}

	// 1. Alles installieren (Nvidium: Bedingung unbekannt = wählbar; lodsync hat im Rückfall keinen Hash).
	p, _ := schritt("installieren", Auswahl{Gewaehlt: []string{"sodium", "distanthorizons", "nvidium", "iris", "lodsync"}}, katalog)
	for _, k := range p.Konflikte {
		if k.ID != "lodsync" || k.Art != "nicht_verfuegbar" {
			t.Errorf("unerwarteter Konflikt: %+v", k)
		}
	}
	z := scan("installieren", katalog)
	for _, id := range []string{"fabric-api", "sodium", "distanthorizons", "nvidium", "iris"} {
		e := z.von(id)
		if e.Status != StatusEigen || !e.An {
			t.Errorf("%s: %+v", id, e)
		}
		// Die Datei im Ordner ist genau die des Katalogs (SHA-512, Mod-ID aus der fabric.mod.json).
		for _, m := range katalog {
			if m.ID != id {
				continue
			}
			if h := hashDatei(t, filepath.Join(dir, e.Datei)); h != m.SHA512 {
				t.Errorf("%s: SHA-512 %s…, Katalog %s…", id, h[:12], m.SHA512[:12])
			}
			if info, err := LiesJar(filepath.Join(dir, e.Datei)); err != nil || info.ModID != m.ModID {
				t.Errorf("%s: fabric.mod.json: %+v %v", id, info, err)
			}
		}
	}
	if e := z.von("lodsync"); e.Status != StatusNichtVerfuegbar {
		t.Errorf("lodsync: %+v", e)
	}
	zeige("nach dem Installieren")

	// 2. Ausschalten (Nvidium und Iris), alles andere bleibt an.
	downloads.Store(0)
	schritt("ausschalten", Auswahl{Gewaehlt: []string{"sodium", "distanthorizons"}}, katalog)
	z = scan("ausschalten", katalog)
	for id, an := range map[string]bool{"fabric-api": true, "sodium": true, "distanthorizons": true, "nvidium": false, "iris": false} {
		if e := z.von(id); e.Status != StatusEigen || e.An != an {
			t.Errorf("%s: %+v (an=%v erwartet)", id, e, an)
		}
	}
	zeige("nach dem Ausschalten")

	// 3. Einschalten: ohne neuen Download.
	schritt("einschalten", Auswahl{Gewaehlt: []string{"sodium", "distanthorizons", "nvidium", "iris"}}, katalog)
	if n := downloads.Load(); n != 0 {
		t.Errorf("Einschalten hat %d mal geladen", n)
	}
	z = scan("einschalten", katalog)
	for _, id := range []string{"fabric-api", "sodium", "distanthorizons", "nvidium", "iris"} {
		if e := z.von(id); e.Status != StatusEigen || !e.An {
			t.Errorf("%s: %+v", id, e)
		}
	}

	// 4. Update-Prüfung: Der Katalog nennt für Sodium eine neuere (Beta-)Version von Modrinth.
	neu := append([]api.ClientMod(nil), katalog...)
	for i := range neu {
		if neu[i].ID == "sodium" {
			neu[i].Version = "0.9.4-beta.1"
			neu[i].URL = "https://cdn.modrinth.com/data/AANobbMI/versions/Ql1mFeyg/sodium-fabric-0.9.4-beta.1%2Bmc26.2.jar"
			neu[i].SHA512 = "2f5c69b7b31283ffe6c85c93964e763ffd72886e77ef76b0689e346f3a3cdeb7c4166d51bd811f80e247716d2276fd4099c2b3b9569ab6d1c522109590ac025c"
			neu[i].Size = 1919212
		}
	}
	if e := scan("Katalog mit neuerem Sodium", neu).von("sodium"); e.Status != StatusUpdate || e.Version != "0.9.2+mc26.2" {
		t.Errorf("Update-Prüfung: %+v", e)
	}
	schritt("aktualisieren (Sodium 0.9.4-beta.1)", Auswahl{Gewaehlt: []string{"sodium", "distanthorizons", "nvidium", "iris"}}, neu)
	if e := scan("aktualisiert", neu).von("sodium"); e.Status != StatusEigen || !strings.HasPrefix(e.Version, "0.9.4-beta.1") {
		t.Errorf("nach dem Update: %+v", e)
	}
	zeige("nach dem Update")

	// 5. Entfernen: alles Eigene geht, nichts bleibt außer der Liste.
	schritt("entfernen", Auswahl{Entfernen: []string{"fabric-api", "sodium", "distanthorizons", "nvidium", "iris"}}, neu)
	zeige("nach dem Entfernen")
	if got := ohneListe(namen(t, dir)); len(got) != 0 {
		t.Errorf("Ordner nicht leer: %v", got)
	}
	if l := LeseListe(dir).Liste; len(l.Mods) != 0 {
		t.Errorf("Liste: %+v", l)
	}
	fmt.Fprintln(os.Stderr, "Echt-Test fertig")
}
