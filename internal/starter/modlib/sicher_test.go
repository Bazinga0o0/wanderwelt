package modlib

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// zipMit baut ein Zip mit den angegebenen Einträgen (Name -> Inhalt).
func zipMit(t *testing.T, eintraege ...[2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range eintraege {
		w, err := zw.Create(e[0])
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, e[1])
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestLiesJar(t *testing.T) {
	dir := t.TempDir()
	gut := `{"schemaVersion":1,"id":"sodium","version":"0.9.2+mc26.2","name":"Sodium"}`
	bomb := `{"id":"sodium","version":"1","pad":"` + strings.Repeat("A", 2<<20) + `"}`
	cases := []struct {
		name string
		data []byte
		ok   bool
		want JarInfo
		fehl string
	}{
		{"gültig", zipMit(t, [2]string{"fabric.mod.json", gut}), true, JarInfo{"sodium", "0.9.2+mc26.2", "Sodium"}, ""},
		{"mit Byte-Order-Mark", zipMit(t, [2]string{"fabric.mod.json", "\ufeff" + gut}), true, JarInfo{"sodium", "0.9.2+mc26.2", "Sodium"}, ""},
		{"ohne fabric.mod.json", zipMit(t, [2]string{"META-INF/MANIFEST.MF", "x"}), false, JarInfo{}, "keine fabric.mod.json"},
		{"in Unterordner nicht gültig", zipMit(t, [2]string{"sub/fabric.mod.json", gut}), false, JarInfo{}, "keine fabric.mod.json"},
		{"doppelt", zipMit(t, [2]string{"fabric.mod.json", gut}, [2]string{"fabric.mod.json", gut}), false, JarInfo{}, "mehrfach"},
		{"Zip-Bombe (2 MiB JSON, winzig gepackt)", zipMit(t, [2]string{"fabric.mod.json", bomb}), false, JarInfo{}, "zu groß"},
		{"kein JSON", zipMit(t, [2]string{"fabric.mod.json", "{nicht json"}), false, JarInfo{}, "ungültig"},
		{"Mod-ID mit Pfadtrick", zipMit(t, [2]string{"fabric.mod.json", `{"id":"../x","version":"1"}`}), false, JarInfo{}, "ungültige Mod-ID"},
		{"Mod-ID in Großbuchstaben", zipMit(t, [2]string{"fabric.mod.json", `{"id":"Sodium","version":"1"}`}), false, JarInfo{}, "ungültige Mod-ID"},
		{"Mod-ID fehlt", zipMit(t, [2]string{"fabric.mod.json", `{"version":"1"}`}), false, JarInfo{}, "ungültige Mod-ID"},
		{"Pfadtricks in anderen Einträgen stören nicht", zipMit(t, [2]string{"../../evil.txt", "x"}, [2]string{"/abs/evil", "x"}, [2]string{"fabric.mod.json", gut}), true, JarInfo{"sodium", "0.9.2+mc26.2", "Sodium"}, ""},
		{"Steuerzeichen im Namen werden entfernt", zipMit(t, [2]string{"fabric.mod.json", `{"id":"sodium","version":"1\u0007\u001b[31m","name":"a\nb"}`}), true, JarInfo{"sodium", "1[31m", "ab"}, ""},
		{"kein Zip", []byte("das ist kein zip"), false, JarInfo{}, "kein gültiges Zip"},
		{"abgeschnittenes Zip", zipMit(t, [2]string{"fabric.mod.json", gut})[:30], false, JarInfo{}, "kein gültiges Zip"},
		{"leere Datei", nil, false, JarInfo{}, "kein gültiges Zip"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(dir, "x.jar")
			os.WriteFile(p, c.data, 0o644)
			got, err := LiesJar(p)
			if c.ok {
				if err != nil || got != c.want {
					t.Fatalf("got %+v, %v; erwartet %+v", got, err, c.want)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.fehl) {
				t.Fatalf("err = %v, erwartet Teil %q", err, c.fehl)
			}
		})
	}
	if _, err := LiesJar(filepath.Join(dir, "gibtsnicht.jar")); err == nil {
		t.Error("fehlende Datei: kein Fehler")
	}
	if _, err := LiesJar(dir); err == nil {
		t.Error("Ordner: kein Fehler")
	}
}

func TestLiesJarGroessenlimit(t *testing.T) {
	old := maxJarBytes
	maxJarBytes = 50
	defer func() { maxJarBytes = old }()
	p := filepath.Join(t.TempDir(), "gross.jar")
	os.WriteFile(p, zipMit(t, [2]string{"fabric.mod.json", `{"id":"sodium","version":"1"}`}, [2]string{"x", strings.Repeat("Z", 5000)}), 0o644)
	if _, err := LiesJar(p); err == nil || !strings.Contains(err.Error(), "größer") {
		t.Errorf("err = %v", err)
	}
	if _, err := HashDatei(p); err == nil {
		t.Error("HashDatei ohne Limit")
	}
}

// Lügt der Kopf über die Größe der fabric.mod.json, zählt, was wirklich
// gelesen wird.
func TestLiesJarLuegenderKopf(t *testing.T) {
	old := maxModJSONBytes
	maxModJSONBytes = 100
	defer func() { maxModJSONBytes = old }()
	dir := t.TempDir()
	p := filepath.Join(dir, "x.jar")
	// Gespeichert (ohne Kompression) mit großem Inhalt.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "fabric.mod.json", Method: zip.Store})
	io.WriteString(w, `{"id":"sodium","version":"1","pad":"`+strings.Repeat("A", 500)+`"}`)
	zw.Close()
	os.WriteFile(p, buf.Bytes(), 0o644)
	if _, err := LiesJar(p); err == nil || !strings.Contains(err.Error(), "zu groß") {
		t.Errorf("err = %v", err)
	}
}

func TestListeKaputtUndFehlend(t *testing.T) {
	dir := ordner(t)
	if i := LeseListe(dir); i.Kaputt || i.Vorhanden || len(i.Liste.Mods) != 0 {
		t.Errorf("fehlende Liste: %+v", i)
	}
	for name, inhalt := range map[string]string{
		"kein JSON": "{nope", "leer": "", "Array statt Objekt": "[1,2]", "Zahl": "7",
	} {
		os.WriteFile(filepath.Join(dir, ListeName), []byte(inhalt), 0o644)
		if i := LeseListe(dir); !i.Kaputt || len(i.Liste.Mods) != 0 {
			t.Errorf("%s: %+v", name, i)
		}
	}
	// Zu groß.
	os.WriteFile(filepath.Join(dir, ListeName), bytes.Repeat([]byte(" "), maxListeBytes+1), 0o644)
	if i := LeseListe(dir); !i.Kaputt {
		t.Errorf("zu groß: %+v", i)
	}
	// Ordner statt Datei.
	os.Remove(filepath.Join(dir, ListeName))
	os.Mkdir(filepath.Join(dir, ListeName), 0o755)
	if i := LeseListe(dir); !i.Kaputt {
		t.Errorf("Ordner als Liste: %+v", i)
	}
}

func TestKaputteListeWirdBeiseiteGelegtUndAlteDateienBleibenUnberuehrt(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	// Die Liste geht kaputt.
	os.WriteFile(filepath.Join(dir, ListeName), []byte("{kaputt"), 0o644)
	z, _ := v.Lesen(context.Background(), dir, "26.2", k.Katalog())
	if !z.ListeKaputt {
		t.Fatal("kaputte Liste nicht erkannt")
	}
	// Die Dateien gelten nicht mehr als eigen: gleicher Hash = mitgenutzt, nie angefasst.
	if e := z.von("sodium"); e.Status != StatusMitgenutzt {
		t.Errorf("sodium: %+v", e)
	}
	// Alles abwählen: nichts wird ausgeschaltet oder gelöscht.
	p, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Entfernen: []string{"sodium", "fabric-api"}})
	if err != nil || len(res.Fehler) != 0 {
		t.Fatal(err, res.Fehler)
	}
	for _, a := range p.Aktionen {
		if a.Art == AktionAusschalten || a.Art == AktionEntfernen {
			t.Errorf("Aktion bei kaputter Liste: %+v", a)
		}
	}
	if got := ohneListe(namen(t, dir)); len(got) != 2 {
		t.Errorf("Ordner: %v", got)
	}
	// Beim nächsten Schreiben wird die kaputte Liste aufgehoben.
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}, Entfernen: []string{}})
	b, err := os.ReadFile(filepath.Join(dir, ListeName+".kaputt"))
	if err != nil || string(b) != "{kaputt" {
		t.Errorf("Sicherung: %q, %v", b, err)
	}
	if i := LeseListe(dir); i.Kaputt {
		t.Errorf("Liste ist weiter kaputt")
	}
}

// Eine manipulierte Liste darf Wanderwelt nicht zu fremden Dateien lenken.
func TestManipulierteListeWirdVerworfen(t *testing.T) {
	k := standardKatalog(t)
	dir := ordner(t)
	eltern := filepath.Dir(dir)
	opfer := schreibe(t, eltern, "opfer.jar", k.mod("sodium").Bytes)
	h := k.mod("sodium").SHA512
	liste := map[string]any{"format": 1, "mods": []map[string]any{
		{"id": "sodium", "mod_id": "sodium", "version": "1", "sha512": h, "datei": "../opfer.jar", "modus": "eigen"},
		{"id": "nvidium", "mod_id": "nvidium", "version": "1", "sha512": h, "datei": `..\opfer.jar`, "modus": "eigen"},
		{"id": "fabric-api", "mod_id": "fabric-api", "version": "1", "sha512": h, "datei": "C:\\opfer.jar", "modus": "eigen"},
		{"id": "distanthorizons", "mod_id": "distanthorizons", "version": "1", "sha512": h, "datei": "/etc/opfer.jar", "modus": "eigen"},
		{"id": "lodsync", "mod_id": "wanderwelt-lodsync", "version": "1", "sha512": h, "datei": "ä.jar", "modus": "eigen"},
		{"id": "../x", "mod_id": "x", "version": "1", "sha512": h, "datei": "x.jar", "modus": "eigen"},
		{"id": "iris", "mod_id": "iris", "version": "1", "sha512": "abc", "datei": "iris.jar", "modus": "eigen"},
		{"id": "iris2", "mod_id": "iris", "version": "1", "sha512": h, "datei": "iris.jar", "modus": "eigen.exe"},
	}, "ausstehend": []map[string]any{
		{"art": "entfernen", "id": "sodium", "datei": "../opfer.jar"},
		{"art": "formatieren", "id": "sodium", "datei": "sodium.jar"},
	}}
	b, _ := json.Marshal(liste)
	os.WriteFile(filepath.Join(dir, ListeName), b, 0o644)
	i := LeseListe(dir)
	if len(i.Liste.Mods) != 0 || len(i.Liste.Ausstehend) != 0 || i.Verworfen != 10 {
		t.Fatalf("Liste: %+v", i)
	}
	// Auch Ausstehendes und Entfernen finden das Opfer nicht.
	v := testVerwalter(neuerHoler(k))
	v.AusstehendeAnwenden(dir)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Entfernen: []string{"sodium", "nvidium"}})
	if hashDatei(t, opfer) != h {
		t.Errorf("Datei außerhalb wurde verändert")
	}
}

func TestListeKannEinListeneintragNichtGegenFremdeDateiVerwenden(t *testing.T) {
	// Die Liste nennt eine Datei, die der Nutzer inzwischen durch eine andere ersetzt hat.
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	ersatz := jarBytes(t, "fabric-api", "9.9.9", "vom-nutzer")
	p := filepath.Join(dir, "fabric-api-0.161.0+26.2.jar")
	os.WriteFile(p, ersatz, 0o644)
	z, _ := v.Lesen(context.Background(), dir, "26.2", k.Katalog())
	if e := z.von("fabric-api"); e.Status != StatusAndereVersion || e.Version != "9.9.9" {
		t.Fatalf("fabric-api: %+v", e)
	}
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Entfernen: []string{"fabric-api"}})
	if hashDatei(t, p) != sha(ersatz) {
		t.Errorf("Ersatzdatei wurde verändert")
	}
}

func TestPruefeOrdner(t *testing.T) {
	d := t.TempDir()
	if err := PruefeOrdner(d); err != nil {
		t.Errorf("normaler Ordner: %v", err)
	}
	for name, p := range map[string]string{"leer": "", "relativ": "mods", "relativ mit ..": `..\mods`} {
		if err := PruefeOrdner(p); !errors.Is(err, ErrOrdner) {
			t.Errorf("%s: %v", name, err)
		}
	}
	fehlt := filepath.Join(d, "gibtsnicht")
	if err := PruefeOrdner(fehlt); !OrdnerFehlt(err) {
		t.Errorf("fehlend: %v", err)
	}
	datei := filepath.Join(d, "datei")
	os.WriteFile(datei, nil, 0o644)
	if err := PruefeOrdner(datei); !errors.Is(err, ErrOrdner) || OrdnerFehlt(err) {
		t.Errorf("Datei: %v", err)
	}
}

// linkOrdner legt einen Link bzw. Verbindungspunkt auf ziel an (Windows:
// Junction ohne besondere Rechte).
func linkOrdner(t *testing.T, art, link, ziel string) {
	t.Helper()
	switch art {
	case "junction":
		if runtime.GOOS != "windows" {
			t.Skip("Junctions gibt es nur unter Windows")
		}
		out, err := exec.Command("cmd", "/c", "mklink", "/J", link, ziel).CombinedOutput()
		if err != nil {
			t.Skipf("mklink /J: %v %s", err, out)
		}
	case "symlink":
		if err := os.Symlink(ziel, link); err != nil {
			t.Skipf("Symlink nicht möglich: %v", err)
		}
	}
}

func TestLinkAlsModsOrdnerWirdAbgelehnt(t *testing.T) {
	for _, art := range []string{"junction", "symlink"} {
		t.Run(art, func(t *testing.T) {
			k := standardKatalog(t)
			h := neuerHoler(k)
			v := testVerwalter(h)
			eltern := t.TempDir()
			echt := filepath.Join(eltern, "echt")
			os.Mkdir(echt, 0o755)
			link := filepath.Join(eltern, "mods")
			linkOrdner(t, art, link, echt)
			if err := PruefeOrdner(link); !errors.Is(err, ErrOrdner) || !strings.Contains(err.Error(), "ist ein Link oder Verbindungspunkt") {
				t.Fatalf("PruefeOrdner: %v", err)
			}
			if _, err := v.Lesen(context.Background(), link, "26.2", k.Katalog()); !errors.Is(err, ErrOrdner) {
				t.Errorf("Lesen: %v", err)
			}
			if _, err := v.Planen(context.Background(), link, "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}}); !errors.Is(err, ErrOrdner) {
				t.Errorf("Planen: %v", err)
			}
			// Selbst mit gültigem Plan für den echten Ordner schreibt Anwenden nicht über den Link.
			p, _ := v.Planen(context.Background(), echt, "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
			if _, err := v.Anwenden(context.Background(), link, "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}}, p.Signatur, nil); !errors.Is(err, ErrOrdner) {
				t.Errorf("Anwenden: %v", err)
			}
			if got := namen(t, echt); len(got) != 0 {
				t.Errorf("Zielordner beschrieben: %v", got)
			}
			if h.zaehler("fabric-api") != 0 {
				t.Errorf("heruntergeladen")
			}
			if out := v.AusstehendeAnwenden(link); out != nil {
				t.Errorf("Ausstehende über Link: %v", out)
			}
		})
	}
}

// Ein Link als Datei im Ordner (zeigt auf eine Datei außerhalb) wird nie
// angefasst oder ausgelesen.
func TestSymlinkDateienImOrdnerBleibenUnberuehrt(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	ausserhalb := schreibe(t, filepath.Dir(dir), "ausserhalb.jar", k.mod("sodium").Bytes)
	if err := os.Symlink(ausserhalb, filepath.Join(dir, "sodium-0.9.2.jar")); err != nil {
		t.Skipf("Symlink nicht möglich: %v", err)
	}
	p, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err != nil || len(res.Fehler) != 0 {
		t.Fatal(err, res.Fehler)
	}
	for _, a := range p.Aktionen {
		if a.ID == "sodium" && (a.Datei != "sodium-0.9.2_wanderwelt.jar" || !a.Umbenannt) {
			t.Errorf("Aktion: %+v", a) // der Linkname gilt als belegt
		}
	}
	if hashDatei(t, ausserhalb) != k.mod("sodium").SHA512 {
		t.Errorf("Ziel des Links verändert")
	}
}

func TestMeshShaderKarte(t *testing.T) {
	ja := []string{"NVIDIA GeForce RTX 4060 Laptop GPU", "NVIDIA GeForce RTX 2060", "NVIDIA GeForce GTX 1650", "NVIDIA GeForce GTX 1660 Ti",
		"NVIDIA GeForce GTX 1650 with Max-Q Design", "Quadro RTX 4000", "NVIDIA TITAN RTX", "NVIDIA RTX A4000", "NVIDIA GeForce RTX 5090",
		"NVIDIA Quadro T1000", "NVIDIA T400", "Tesla T4", "Quadro T2000 with Max-Q Design", "NVIDIA RTX 6000 Ada Generation"}
	nein := []string{"NVIDIA GeForce GTX 1060", "NVIDIA GeForce GTX 1080 Ti", "NVIDIA GeForce GTX 980", "NVIDIA GeForce GT 1030", "Intel(R) UHD Graphics 630",
		"Intel(R) Iris(R) Xe Graphics", "AMD Radeon RTX Fake", "AMD Radeon(TM) Graphics", "Radeon RX 6800 XT", "Microsoft Basic Display Adapter", "",
		"Citrix Indirect Display", "Quadro P2000", "NVIDIA GeForce MX150", "NVIDIA Tesla V100", "Parsec Virtual Display Adapter", "XTX", "Intel T400"}
	for _, n := range ja {
		if !MeshShaderKarte(n) {
			t.Errorf("%q sollte erkannt werden", n)
		}
	}
	for _, n := range nein {
		if MeshShaderKarte(n) {
			t.Errorf("%q sollte nicht erkannt werden", n)
		}
	}
}

func TestErkenneGPU(t *testing.T) {
	ctx := context.Background()
	g := ErkenneGPU(ctx, func(context.Context) ([]string, error) {
		return []string{"Intel(R) UHD Graphics", "NVIDIA GeForce RTX 3050 Laptop GPU"}, nil
	})
	if !g.NVIDIA || g.Unbekannt || len(g.Karten) != 2 {
		t.Errorf("Notebook: %+v", g)
	}
	if b := g.Bedingungen(); !b.NVIDIA || b.Unbekannt || !b.Erfuellt("nvidia") || !b.Erfuellt("") {
		t.Errorf("Bedingungen: %+v", b)
	}
	g = ErkenneGPU(ctx, func(context.Context) ([]string, error) { return []string{"AMD Radeon RX 7800 XT"}, nil })
	if g.NVIDIA || g.Unbekannt || g.Bedingungen().Erfuellt("nvidia") {
		t.Errorf("AMD: %+v", g)
	}
	// Fehler und leere Antwort: unbekannt, nie „keine NVIDIA“.
	for name, f := range map[string]GPUAbfrage{
		"Fehler": func(context.Context) ([]string, error) { return nil, errors.New("powershell fehlt") },
		"leer":   func(context.Context) ([]string, error) { return []string{" ", ""}, nil },
		"Fehler mit Namen": func(context.Context) ([]string, error) {
			return []string{"NVIDIA GeForce RTX 3050"}, errors.New("halb")
		},
	} {
		g = ErkenneGPU(ctx, f)
		if !g.Unbekannt || g.NVIDIA || g.Fehler == "" || !g.Bedingungen().Erfuellt("nvidia") {
			t.Errorf("%s: %+v", name, g)
		}
	}
	// Frist: eine hängende Abfrage endet mit Abbruch des Kontexts.
	ctx2, cancel := context.WithCancel(ctx)
	cancel()
	g = ErkenneGPU(ctx2, func(c context.Context) ([]string, error) { <-c.Done(); return nil, c.Err() })
	if !g.Unbekannt {
		t.Errorf("hängende Abfrage: %+v", g)
	}
	// Unbekannte Bedingung ist nie erfüllt.
	if (Bedingungen{NVIDIA: true}).Erfuellt("amd") {
		t.Error("unbekannte Bedingung erfüllt")
	}
}

func TestRueckfallKatalog(t *testing.T) {
	list, err := Rueckfall()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"fabric-api": "0.161.0+26.2", "sodium": "0.9.2", "distanthorizons": "3.3.3-26.2", "nvidium": "0.4.4-beta6-26.2", "iris": "1.11.4+26.2", "lodsync": "0.2.0"}
	if len(list) != len(want) {
		t.Fatalf("%d Einträge", len(list))
	}
	for _, m := range list {
		if want[m.ID] != m.Version || m.MCVersion != "26.2" || m.Loader != "fabric" {
			t.Errorf("%s: %+v", m.ID, m)
		}
		if m.ID == "lodsync" {
			if m.SHA512 != "" || !strings.HasPrefix(m.URL, "wanderwelt:wanderwelt-lodsync-26.2-") {
				t.Errorf("lodsync: %+v", m)
			}
			continue
		}
		if len(m.SHA512) != 128 || m.Size <= 0 || !strings.HasPrefix(m.URL, "https://cdn.modrinth.com/data/") {
			t.Errorf("%s: %+v", m.ID, m)
		}
		if _, err := api.ClientModDatei(m); err != nil {
			t.Errorf("%s: %v", m.ID, err)
		}
	}
	byID := map[string]api.ClientMod{}
	for _, m := range list {
		byID[m.ID] = m
	}
	if byID["nvidium"].Bedingung != "nvidia" || byID["nvidium"].Hinweis == "" || !strings.Contains(byID["nvidium"].Hinweis, "Mit aktiven Shadern arbeitet Nvidium nicht") {
		t.Errorf("nvidium: %+v", byID["nvidium"])
	}
	if byID["iris"].Voreinstellung != "aus" || byID["sodium"].Voreinstellung != "an" {
		t.Errorf("Voreinstellungen: iris %q sodium %q", byID["iris"].Voreinstellung, byID["sodium"].Voreinstellung)
	}
	// Kein Konflikt-Eintrag zwischen Nvidium und Iris.
	for _, d := range append(byID["nvidium"].AbhaengigVon, byID["iris"].AbhaengigVon...) {
		if d == "iris" || d == "nvidium" {
			t.Errorf("Nvidium und Iris hängen aneinander: %v", d)
		}
	}
	for _, m := range list {
		if strings.Contains(strings.ToLower(m.ID+m.Name), "meshelium") {
			t.Errorf("Meshelium im Katalog")
		}
	}
	// Der Rückfall lässt sich über den Verwalter lesen; lodsync ist nicht verfügbar.
	v := testVerwalter(nil)
	z, err := v.Lesen(context.Background(), ordner(t), "26.2", list)
	if err != nil {
		t.Fatal(err)
	}
	if e := z.von("lodsync"); e.Status != StatusNichtVerfuegbar {
		t.Errorf("lodsync: %+v", e)
	}
	if e := z.von("sodium"); e.Status != StatusNichtInstalliert {
		t.Errorf("sodium: %+v", e)
	}
}

func TestDekodiereKatalogStreng(t *testing.T) {
	gut := `{"id":"a","name":"A","kategorie":"kern","mc_version":"26.2","version":"1","url":"wanderwelt:a-1.jar","sha512":"` + strings.Repeat("a", 128) + `","mod_id":"amod"}`
	raw := func(s ...string) []json.RawMessage {
		var out []json.RawMessage
		for _, x := range s {
			out = append(out, json.RawMessage(x))
		}
		return out
	}
	list, probleme := DekodiereKatalog(raw(gut), true)
	if len(list) != 1 || len(probleme) != 0 {
		t.Fatalf("gut: %v %v", list, probleme)
	}
	if list[0].Voreinstellung != "aus" || list[0].Loader != "fabric" {
		t.Errorf("Normalisierung: %+v", list[0])
	}
	cases := map[string]string{
		"unbekanntes Feld":        strings.Replace(gut, `"id":"a"`, `"id":"a","neu":1`, 1),
		"Text danach":             gut + " x",
		"falscher Typ":            strings.Replace(gut, `"version":"1"`, `"version":1`, 1),
		"kein Objekt":             `"text"`,
		"Hash fehlt":              strings.Replace(gut, `"sha512":"`+strings.Repeat("a", 128)+`",`, "", 1),
		"Hash zu kurz":            strings.Replace(gut, strings.Repeat("a", 128), strings.Repeat("a", 127), 1),
		"fremder Host":            strings.Replace(gut, "wanderwelt:a-1.jar", "https://evil.example/a-1.jar", 1),
		"http statt https":        strings.Replace(gut, "wanderwelt:a-1.jar", "http://cdn.modrinth.com/data/x/versions/y/a-1.jar", 1),
		"Host mit Anmeldedaten":   strings.Replace(gut, "wanderwelt:a-1.jar", "https://cdn.modrinth.com@evil.example/data/x/a-1.jar", 1),
		"Host mit Port":           strings.Replace(gut, "wanderwelt:a-1.jar", "https://cdn.modrinth.com:8443/data/x/a-1.jar", 1),
		"Unterhost":               strings.Replace(gut, "wanderwelt:a-1.jar", "https://evil.cdn.modrinth.com/data/x/a-1.jar", 1),
		"Host zusätzlich":         strings.Replace(gut, "wanderwelt:a-1.jar", "https://cdn.modrinth.com.evil.example/data/x/a-1.jar", 1),
		"Kategorie unbekannt":     strings.Replace(gut, `"kern"`, `"magie"`, 1),
		"Bedingung unbekannt":     strings.Replace(gut, `"kategorie"`, `"bedingung":"amd","kategorie"`, 1),
		"Abhängigkeit fehlt":      strings.Replace(gut, `"kategorie"`, `"abhaengig_von":["b"],"kategorie"`, 1),
		"Abhängigkeit von sich":   strings.Replace(gut, `"kategorie"`, `"abhaengig_von":["a"],"kategorie"`, 1),
		"Loader forge":            strings.Replace(gut, `"kategorie"`, `"loader":"forge","kategorie"`, 1),
		"Mod-ID ungültig":         strings.Replace(gut, `"amod"`, `"A Mod"`, 1),
		"ID mit Pfadtrick":        strings.Replace(gut, `"id":"a"`, `"id":"../a"`, 1),
		"Größe negativ":           strings.Replace(gut, `"mod_id"`, `"size":-5,"mod_id"`, 1),
		"Größe über 128 MiB":      strings.Replace(gut, `"mod_id"`, `"size":134217729,"mod_id"`, 1),
		"Steuerzeichen im Namen":  strings.Replace(gut, `"name":"A"`, `"name":"A\u0007"`, 1),
		"Dateiname mit Umlaut":    strings.Replace(gut, "wanderwelt:a-1.jar", "wanderwelt:ä-1.jar", 1),
		"Dateiname mit Pfad":      strings.Replace(gut, "wanderwelt:a-1.jar", "wanderwelt:../a-1.jar", 1),
		"Dateiname ohne .jar":     strings.Replace(gut, "wanderwelt:a-1.jar", "wanderwelt:a-1.exe", 1),
		"Version mit Leerzeichen": strings.Replace(gut, `"version":"1"`, `"version":"1 2"`, 1),
		"Voreinstellung":          strings.Replace(gut, `"kategorie"`, `"voreinstellung":"vielleicht","kategorie"`, 1),
	}
	for name, c := range cases {
		list, probleme := DekodiereKatalog(raw(c), true)
		if len(list) != 0 || len(probleme) == 0 {
			t.Errorf("%s: angenommen: %v %v", name, list, probleme)
		}
	}
	// Ein schlechter Eintrag nimmt die guten nicht mit; Doppelte fliegen raus.
	zwei := strings.Replace(gut, `"id":"a"`, `"id":"b"`, 1)
	zwei = strings.Replace(zwei, `"amod"`, `"bmod"`, 1)
	zwei = strings.Replace(zwei, "a-1.jar", "b-1.jar", 1)
	list, probleme = DekodiereKatalog(raw(gut, `{"id":"x","unbekannt":1}`, zwei, gut), true)
	if len(list) != 2 || len(probleme) != 2 {
		t.Errorf("gemischt: %v %v", list, probleme)
	}
	// Abhängigkeitskreis: der ganze Katalog ist unbrauchbar.
	a := strings.Replace(gut, `"kategorie"`, `"abhaengig_von":["b"],"kategorie"`, 1)
	b := strings.Replace(zwei, `"kategorie"`, `"abhaengig_von":["a"],"kategorie"`, 1)
	list, probleme = DekodiereKatalog(raw(a, b), true)
	if len(list) != 0 || len(probleme) == 0 || !strings.Contains(strings.Join(probleme, "|"), "Kreis") {
		t.Errorf("Kreis: %v %v", list, probleme)
	}
	// Zu viele Einträge.
	var viele []json.RawMessage
	for i := range api.MaxClientMods + 3 {
		x := strings.Replace(gut, `"id":"a"`, fmt.Sprintf(`"id":"m%d"`, i), 1)
		x = strings.Replace(x, `"amod"`, fmt.Sprintf(`"mod%d"`, i), 1)
		x = strings.Replace(x, "a-1.jar", fmt.Sprintf("m%d.jar", i), 1)
		viele = append(viele, json.RawMessage(x))
	}
	if list, _ := DekodiereKatalog(viele, true); len(list) != api.MaxClientMods {
		t.Errorf("zu viele: %d", len(list))
	}
}

// ---- Holer ----

func modrinthTestClient(t *testing.T, handler http.Handler) (*http.Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.ServerName = "example.com" // das Zertifikat des Testservers
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	return &http.Client{Transport: tr, CheckRedirect: nurModrinth}, srv
}

func TestStandardHolerHTTPS(t *testing.T) {
	var gesehenHost, gesehenUA string
	c, _ := modrinthTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gesehenHost, gesehenUA = r.Host, r.Header.Get("User-Agent")
		switch r.URL.Path {
		case "/data/a/versions/b/x.jar":
			w.Write([]byte("inhalt"))
		case "/data/a/versions/b/weg.jar":
			http.Redirect(w, r, "https://evil.example/data/x.jar", http.StatusFound)
		case "/data/a/versions/b/intern.jar":
			http.Redirect(w, r, "https://cdn.modrinth.com/data/a/versions/b/x.jar", http.StatusFound)
		case "/data/a/versions/b/http.jar":
			http.Redirect(w, r, "http://cdn.modrinth.com/data/a/versions/b/x.jar", http.StatusFound)
		case "/data/a/versions/b/fehlt.jar":
			http.NotFound(w, r)
		case "/data/a/versions/b/limit.jar":
			http.Error(w, "zu viele", http.StatusTooManyRequests)
		default:
			http.Error(w, "kaputt", http.StatusInternalServerError)
		}
	}))
	h := StandardHoler(nil, c)
	hole := func(url string) (string, error) {
		rc, _, err := h.Hole(context.Background(), api.ClientMod{ID: "x", Name: "X", URL: url})
		if err != nil {
			return "", err
		}
		defer rc.Close()
		b, _ := io.ReadAll(rc)
		return string(b), nil
	}
	if s, err := hole("https://cdn.modrinth.com/data/a/versions/b/x.jar"); err != nil || s != "inhalt" {
		t.Fatalf("%q %v", s, err)
	}
	if gesehenHost != "cdn.modrinth.com" || gesehenUA != "wanderwelt-starter" {
		t.Errorf("Host %q, UA %q", gesehenHost, gesehenUA)
	}
	if s, err := hole("https://cdn.modrinth.com/data/a/versions/b/intern.jar"); err != nil || s != "inhalt" {
		t.Errorf("interne Umleitung: %q %v", s, err)
	}
	for _, u := range []string{"https://cdn.modrinth.com/data/a/versions/b/weg.jar", "https://cdn.modrinth.com/data/a/versions/b/http.jar"} {
		if _, err := hole(u); err == nil || !strings.Contains(err.Error(), "nicht erlaubt") {
			t.Errorf("%s: %v", u, err)
		}
	}
	// 404: dauerhaft; 429 und 500: Wiederholung möglich.
	if _, err := hole("https://cdn.modrinth.com/data/a/versions/b/fehlt.jar"); !errors.Is(err, ErrDauerhaft) {
		t.Errorf("404: %v", err)
	}
	for _, u := range []string{"limit", "boese"} {
		if _, err := hole("https://cdn.modrinth.com/data/a/versions/b/" + u + ".jar"); err == nil || errors.Is(err, ErrDauerhaft) {
			t.Errorf("%s: %v", u, err)
		}
	}
	// Nie ein anderer Host oder ein anderes Schema, auch wenn der Katalog es nennt.
	for _, u := range []string{"http://cdn.modrinth.com/data/a/versions/b/x.jar", "https://evil.example/data/a/x.jar", "ftp://cdn.modrinth.com/data/x.jar",
		"file:///c:/x.jar", "https://cdn.modrinth.com/../x.jar", "https://cdn.modrinth.com:444/data/x.jar", ""} {
		if _, err := hole(u); !errors.Is(err, ErrDauerhaft) {
			t.Errorf("%q: %v", u, err)
		}
	}
	if gesehenHost != "cdn.modrinth.com" {
		t.Errorf("zuletzt wurde %q angefragt", gesehenHost)
	}
}

type koordAttrappe struct {
	namen []string
	body  string
	err   error
}

func (k *koordAttrappe) Artifact(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	k.namen = append(k.namen, name)
	if k.err != nil {
		return nil, 0, k.err
	}
	return io.NopCloser(strings.NewReader(k.body)), int64(len(k.body)), nil
}

func TestStandardHolerKoordinator(t *testing.T) {
	k := &koordAttrappe{body: "daten"}
	h := StandardHoler(k, nil)
	rc, size, err := h.Hole(context.Background(), api.ClientMod{ID: "x", Name: "X", URL: "wanderwelt:wanderwelt-lodsync-26.2-0.2.0.jar"})
	if err != nil || size != 5 {
		t.Fatal(size, err)
	}
	rc.Close()
	if len(k.namen) != 1 || k.namen[0] != "wanderwelt-lodsync-26.2-0.2.0.jar" {
		t.Errorf("Namen: %v", k.namen)
	}
	for _, u := range []string{"wanderwelt:../x.jar", "wanderwelt:a/b.jar", "wanderwelt:", "wanderwelt:a b.jar"} {
		if _, _, err := h.Hole(context.Background(), api.ClientMod{ID: "x", URL: u}); !errors.Is(err, ErrDauerhaft) {
			t.Errorf("%q: %v", u, err)
		}
	}
	if len(k.namen) != 1 {
		t.Errorf("ungültige Namen erreichten den Koordinator: %v", k.namen)
	}
	if _, _, err := StandardHoler(nil, nil).Hole(context.Background(), api.ClientMod{ID: "x", URL: "wanderwelt:a.jar"}); !errors.Is(err, ErrDauerhaft) {
		t.Errorf("ohne Koordinator: %v", err)
	}
}

// Die Moduswerte, nach denen PruefeOrdner einen Link erkennt (unter Windows
// ist ein Verbindungspunkt ModeIrregular, ein Symlink ModeSymlink).
func TestIstLink(t *testing.T) {
	for m, want := range map[os.FileMode]bool{
		os.ModeSymlink: true, os.ModeIrregular: true, os.ModeSymlink | os.ModeDir: true, os.ModeIrregular | 0o666: true,
		os.ModeDir | 0o755: false, 0o644: false, os.ModeDevice: false, os.ModeNamedPipe: false,
	} {
		if istLink(m) != want {
			t.Errorf("istLink(%v) = %v", m, !want)
		}
	}
}

// plaziere überschreibt nie: weder über den harten Link noch im Rückfall ohne
// Link-Unterstützung (etwa FAT).
func TestPlaziereUeberschreibtNie(t *testing.T) {
	for name, link := range map[string]func(a, b string) error{
		"mit Link":        nil,
		"ohne Link":       func(a, b string) error { return errors.New("nicht unterstützt") },
		"Link sagt exist": func(a, b string) error { return fs.ErrExist },
	} {
		t.Run(name, func(t *testing.T) {
			v := testVerwalter(nil)
			v.Link = link
			dir := ordner(t)
			tmp := schreibe(t, dir, ".wanderwelt-x.tmp", []byte("neu"))
			ziel := schreibe(t, dir, "x.jar", []byte("alt"))
			if err := v.plaziere(tmp, ziel); !errors.Is(err, fs.ErrExist) {
				t.Fatalf("err = %v", err)
			}
			if b, _ := os.ReadFile(ziel); string(b) != "alt" {
				t.Errorf("Ziel überschrieben: %q", b)
			}
			if _, err := os.Stat(tmp); err != nil {
				t.Errorf("Temp-Datei weg: %v", err)
			}
			// Ist das Ziel frei, wird es angelegt (und die Temp-Datei geht weg oder wird umbenannt).
			os.Remove(ziel)
			if err := v.plaziere(tmp, ziel); err != nil && name != "Link sagt exist" {
				t.Fatalf("freies Ziel: %v", err)
			}
		})
	}
}

// Meldet der Anbieter eine andere Größe als der Katalog, wird gar nicht erst
// gelesen.
func TestFalscheGroesseVomAnbieterLiestNichts(t *testing.T) {
	k := standardKatalog(t)
	var gelesen int
	v := testVerwalter(HolerFunc(func(ctx context.Context, m api.ClientMod) (io.ReadCloser, int64, error) {
		body := readerFunc(func(p []byte) (int, error) { gelesen++; return 0, io.EOF })
		return io.NopCloser(body), m.Size + 7, nil
	}))
	v.Versuche = 1
	_, res, err := fuehreAus(t, v, ordner(t), k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if err != nil || len(res.Fehler) != 1 || !strings.Contains(res.Fehler[0], "meldet") {
		t.Fatalf("%v %v", err, res.Fehler)
	}
	if gelesen != 0 {
		t.Errorf("%d Lesezugriffe trotz falscher Größe", gelesen)
	}
}

// Ist ausgerechnet „x.jar.disabled“ schon da (etwa vom Nutzer), schaltet
// wanderwelt nichts darüber aus.
func TestAusschaltenUeberschreibtNichts(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	fremd := []byte("vom Nutzer")
	stoerer := schreibe(t, dir, "fabric-api-0.161.0+26.2.jar.disabled", fremd)
	_, res, _ := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{})
	if len(res.Aktionen) != 1 || res.Aktionen[0].Ok || len(res.Fehler) != 1 {
		t.Fatalf("Ergebnis: %+v", res)
	}
	if b, _ := os.ReadFile(stoerer); string(b) != string(fremd) {
		t.Errorf("Datei des Nutzers überschrieben")
	}
	if _, err := os.Stat(filepath.Join(dir, "fabric-api-0.161.0+26.2.jar")); err != nil {
		t.Errorf("eigene Datei weg: %v", err)
	}
}

// Die unterste Schicht (Ausführung) prüft selbst, was sie anfasst: nur
// Einträge im Modus „eigen“, nur mit passendem Dateinamen, nur mit
// unverändertem Inhalt. Der Plan erzeugt solche Schritte nie; das hier
// sichert den Fall, dass Zustand oder Liste sich zwischen Plan und Ausführung
// ändern oder jemand die Liste von Hand ändert.
func TestAusfuehrungFasstNurEigeneUnveraenderteDateienAn(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(nil)
	dir := ordner(t)
	b := k.mod("sodium").Bytes
	datei := schreibe(t, dir, "mein.jar", b)
	eintrag := ListenEintrag{ID: "sodium", ModID: "sodium", Version: "0.9", SHA512: sha(b), Datei: "mein.jar", Modus: ModusMitgenutzt}
	r := &lauf{v: v, ordner: dir, info: ListenInfo{Liste: Liste{Format: 1, Mods: []ListenEintrag{eintrag}}}}
	bleibt := func(was string) {
		t.Helper()
		if got, err := os.ReadFile(datei); err != nil || sha(got) == "" {
			t.Fatalf("%s: Datei weg: %v", was, err)
		}
	}

	// Mitgenutzt: gehört dem Nutzer.
	if err := r.pruefeEigen("sodium", datei); err == nil {
		t.Error("pruefeEigen: mitgenutzte Datei freigegeben")
	}
	if err := r.entferneEigene("sodium", "mein.jar"); err == nil {
		t.Error("entferneEigene: mitgenutzte Datei gelöscht")
	}
	bleibt("mitgenutzt")

	// Eigen, aber der Inhalt wurde verändert.
	r.info.Liste.Mods[0].Modus = ModusEigen
	os.WriteFile(datei, append(append([]byte(nil), b...), 1), 0o644)
	if err := r.pruefeEigen("sodium", datei); err == nil || !strings.Contains(err.Error(), "verändert") {
		t.Errorf("pruefeEigen: veränderte Datei: %v", err)
	}
	if err := r.entferneEigene("sodium", "mein.jar"); err == nil {
		t.Error("entferneEigene: veränderte Datei gelöscht")
	}
	bleibt("verändert")

	// Eigen, aber unter anderem Namen als in der Liste.
	os.WriteFile(datei, b, 0o644)
	anderer := schreibe(t, dir, "anderer.jar", b)
	if err := r.pruefeEigen("sodium", anderer); err == nil {
		t.Error("pruefeEigen: Datei unter anderem Namen freigegeben")
	}
	// Eintrag fehlt.
	if err := r.pruefeEigen("iris", datei); err == nil {
		t.Error("pruefeEigen: Datei ohne Listeneintrag freigegeben")
	}
	// Ein Link statt einer Datei.
	if err := os.Symlink(anderer, filepath.Join(dir, "link.jar")); err == nil {
		r.info.Liste.Mods[0].Datei = "link.jar"
		if err := r.pruefeEigen("sodium", filepath.Join(dir, "link.jar")); err == nil {
			t.Error("pruefeEigen: Symlink freigegeben")
		}
		r.info.Liste.Mods[0].Datei = "mein.jar"
	}

	// Eigen, unverändert, richtiger Name: erlaubt, und entfernt wird nur diese Datei.
	if err := r.pruefeEigen("sodium", datei); err != nil {
		t.Errorf("pruefeEigen: %v", err)
	}
	if err := r.entferneEigene("sodium", "mein.jar"); err != nil {
		t.Errorf("entferneEigene: %v", err)
	}
	if _, err := os.Stat(datei); err == nil {
		t.Error("eigene Datei nicht gelöscht")
	}
	if _, err := os.Stat(anderer); err != nil {
		t.Errorf("andere Datei verschwunden: %v", err)
	}
}

// Entsteht das Ziel erst, nachdem der harte Link gescheitert ist (kein
// Link-Support, aber jemand legt die Datei an), überschreibt der Rückfall sie nicht.
func TestPlaziereRueckfallPrueftErneut(t *testing.T) {
	v := testVerwalter(nil)
	dir := ordner(t)
	tmp := schreibe(t, dir, ".wanderwelt-x.tmp", []byte("neu"))
	ziel := filepath.Join(dir, "x.jar")
	v.Link = func(a, b string) error {
		os.WriteFile(b, []byte("vom Nutzer"), 0o644) // taucht „gerade eben“ auf
		return errors.New("nicht unterstützt")
	}
	if err := v.plaziere(tmp, ziel); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(ziel); string(b) != "vom Nutzer" {
		t.Errorf("Ziel überschrieben: %q", b)
	}
}
