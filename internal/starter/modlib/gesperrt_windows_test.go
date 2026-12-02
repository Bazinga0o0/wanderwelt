package modlib

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Echte Windows-Sperre: Hält ein anderes Programm die Jar offen (so wie
// Minecraft), lässt sich die Datei weder umbenennen noch löschen. Wanderwelt
// ändert dann nichts, merkt die Änderung und holt sie nach, sobald die Datei
// frei ist.
func TestEchteWindowsSperre(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api", "sodium"}})

	sodium := filepath.Join(dir, "sodium-0.9.2.jar")
	f, err := os.Open(sodium) // „Minecraft“ hält die Datei offen
	if err != nil {
		t.Fatal(err)
	}
	released := false
	defer func() {
		if !released {
			f.Close()
		}
	}()

	// Ausschalten: gesperrt, gemerkt, Datei unverändert.
	_, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Aktionen) != 1 || !res.Aktionen[0].Gesperrt || len(res.Fehler) != 0 {
		t.Fatalf("Ergebnis: %+v", res)
	}
	if _, err := os.Stat(sodium); err != nil {
		t.Fatalf("Datei muss bleiben: %v", err)
	}
	if got := LeseListe(dir).Liste.Ausstehend; len(got) != 1 || got[0].Art != AktionAusschalten {
		t.Fatalf("Ausstehend: %+v", got)
	}
	if out := v.AusstehendeAnwenden(dir); len(out) != 1 || !out[0].Gesperrt {
		t.Fatalf("weiter gesperrt: %+v", out)
	}

	// Entfernen: ebenfalls gesperrt.
	_, res, _ = fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}, Entfernen: []string{"sodium"}})
	if len(res.Aktionen) != 1 || !res.Aktionen[0].Gesperrt {
		t.Fatalf("Entfernen: %+v", res)
	}
	if _, err := os.Stat(sodium); err != nil {
		t.Fatalf("Datei muss bleiben: %v", err)
	}
	if l := LeseListe(dir).Liste; l.eintrag("sodium") == nil {
		t.Fatalf("Eintrag darf bleiben, solange die Datei da ist")
	}

	// Minecraft beendet: wird nachgeholt (das Entfernen ersetzt das Ausschalten).
	f.Close()
	released = true
	out := v.AusstehendeAnwenden(dir)
	if len(out) != 1 || !out[0].Ok {
		t.Fatalf("nachgeholt: %+v", out)
	}
	if _, err := os.Stat(sodium); err == nil {
		t.Errorf("Datei ist noch da")
	}
	z, _ := v.Lesen(context.Background(), dir, "26.2", k.Katalog())
	if e := z.von("sodium"); e.Status != StatusNichtInstalliert {
		t.Errorf("sodium: %+v", e)
	}
}

// Ein Update bei gesperrter alter Datei lässt die alte Version stehen und
// legt die neue nicht daneben.
func TestEchteWindowsSperreBeiUpdate(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	v := testVerwalter(h)
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	f, err := os.Open(filepath.Join(dir, "sodium-0.9.2.jar"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	k2 := standardKatalog(t)
	k2.Mods[1] = neueMod(t, "sodium", "sodium", "0.9.3", "fabric-api")
	h.k = k2
	_, res, _ := fuehreAus(t, v, dir, k2, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if len(res.Aktionen) != 1 || !res.Aktionen[0].Gesperrt {
		t.Fatalf("Ergebnis: %+v", res)
	}
	if got := ohneListe(namen(t, dir)); !gleichListe(got, []string{"fabric-api-0.161.0+26.2.jar", "sodium-0.9.2.jar"}) {
		t.Errorf("Ordner: %v", got)
	}
}
