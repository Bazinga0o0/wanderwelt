package modlib

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

func TestInstallierenMitAbhaengigkeiten(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	v := testVerwalter(h)
	dir := ordner(t)

	p, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := arten(p), []string{"installieren:fabric-api", "installieren:sodium"}; !gleichListe(got, want) {
		t.Fatalf("Plan = %v, erwartet %v", got, want)
	}
	if p.Aktionen[0].Grund != "wird von Sodium benötigt" {
		t.Errorf("Grund der Abhängigkeit: %q", p.Aktionen[0].Grund)
	}
	if want := k.mod("fabric-api").Size + k.mod("sodium").Size; p.Datenmenge != want {
		t.Errorf("Datenmenge = %d, erwartet %d", p.Datenmenge, want)
	}
	for _, a := range res.Aktionen {
		if !a.Ok {
			t.Fatalf("Schritt %s: %+v", a.Aktion.ID, a)
		}
	}
	if got, want := ohneListe(namen(t, dir)), []string{"fabric-api-0.161.0+26.2.jar", "sodium-0.9.2.jar"}; !gleichListe(got, want) {
		t.Fatalf("Ordner: %v, erwartet %v", got, want)
	}
	// Keine Temp-Reste, Liste geschrieben.
	for _, n := range namen(t, dir) {
		if strings.HasSuffix(n, TempNachsatz) {
			t.Errorf("Temp-Rest %s", n)
		}
	}
	l := LeseListe(dir)
	if l.Kaputt || len(l.Liste.Mods) != 2 || l.Liste.Mods[0].Modus != ModusEigen {
		t.Fatalf("Liste: %+v", l)
	}
	z, err := v.Lesen(context.Background(), dir, "26.2", k.Katalog())
	if err != nil {
		t.Fatal(err)
	}
	if e := z.von("sodium"); e.Status != StatusEigen || !e.An || e.Version != "0.9.2" {
		t.Errorf("sodium: %+v", e)
	}
	if e := z.von("nvidium"); e.Status != StatusNichtInstalliert {
		t.Errorf("nvidium: %+v", e)
	}
	// Zweiter Plan: nichts mehr zu tun.
	p2, err := v.Planen(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err != nil || !p2.Leer() {
		t.Fatalf("zweiter Plan: %v %v", arten(p2), err)
	}
}

func TestPlanHatKeineNebenwirkung(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	v := testVerwalter(h)
	dir := ordner(t)
	schreibe(t, dir, "fremd.jar", jarBytes(t, "fremd", "1", "x"))
	vorher := namen(t, dir)
	p, err := v.Planen(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium", "lodsync"}})
	if err != nil || p.Leer() {
		t.Fatal(err, p)
	}
	if got := namen(t, dir); !gleichListe(got, vorher) {
		t.Errorf("Planen änderte den Ordner: %v -> %v", vorher, got)
	}
	if n := h.zaehler("sodium"); n != 0 {
		t.Errorf("Planen lud %d mal", n)
	}
	// Reihenfolge: Abhängigkeiten zuerst.
	got := arten(p)
	idx := func(s string) int {
		for i, x := range got {
			if x == s {
				return i
			}
		}
		return -1
	}
	if !(idx("installieren:fabric-api") < idx("installieren:sodium") && idx("installieren:fabric-api") < idx("installieren:distanthorizons") &&
		idx("installieren:distanthorizons") < idx("installieren:lodsync")) {
		t.Errorf("Reihenfolge: %v", got)
	}
}

func TestHashFehlerSchreibtNichts(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	// Gleiche Länge, anderer Inhalt: nur der Hash fällt auf.
	falsch := append([]byte(nil), k.mod("fabric-api").Bytes...)
	falsch[len(falsch)-1] ^= 0xff
	h.Ueber = map[string][]byte{"fabric-api": falsch}
	v := testVerwalter(h)
	dir := ordner(t)

	_, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Fehler) == 0 || !strings.Contains(res.Fehler[0], "Hash") {
		t.Fatalf("Fehler: %v", res.Fehler)
	}
	if n := h.zaehler("fabric-api"); n != 1 {
		t.Errorf("Hashfehler wurde %d mal versucht (dauerhafter Fehler: einmal)", n)
	}
	// Sodium baut auf Fabric API: ohne sie wird es nicht installiert.
	if !res.Aktionen[1].Uebersprungen {
		t.Errorf("sodium: %+v", res.Aktionen[1])
	}
	if got := namen(t, dir); len(got) != 0 {
		t.Errorf("Ordner nicht leer: %v", got)
	}
}

func TestGroessenfehler(t *testing.T) {
	k := standardKatalog(t)
	fab := k.mod("fabric-api")
	cases := map[string][]byte{
		"zu kurz":  fab.Bytes[:len(fab.Bytes)-1],
		"zu lang":  append(append([]byte(nil), fab.Bytes...), 0),
		"zu lang+": append(append([]byte(nil), fab.Bytes...), make([]byte, 5000)...),
	}
	for name, b := range cases {
		t.Run(name, func(t *testing.T) {
			h := neuerHoler(k)
			h.Ueber = map[string][]byte{"fabric-api": b}
			v := testVerwalter(h)
			dir := ordner(t)
			_, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Fehler) != 1 {
				t.Fatalf("Fehler: %v", res.Fehler)
			}
			if got := namen(t, dir); len(got) != 0 {
				t.Errorf("Ordner nicht leer: %v", got)
			}
		})
	}
}

// Der Körper darf nie mehr als size Bytes in die Datei bringen: ein
// Anbieter, der endlos liefert, wird nach size Bytes abgebrochen.
func TestDownloadBegrenztAufKatalogGroesse(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	var gelesen atomic.Int64
	// Der Anbieter liefert „endlos“ – in Wahrheit höchstens 1 MiB (die Katalog-Größe
	// ist wenige hundert Bytes). Selbst ein Fehler im Code schreibt so nie mehr
	// als 1 MiB auf die Platte.
	const hartesEnde = 1 << 20
	h.Mitten = func(id string) io.Reader {
		return io.LimitReader(readerFunc(func(p []byte) (int, error) { gelesen.Add(int64(len(p))); return len(p), nil }), hartesEnde)
	}
	v := testVerwalter(h)
	v.Versuche = 1
	dir := ordner(t)
	_, res, _ := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if len(res.Fehler) != 1 {
		t.Fatalf("Fehler: %v", res.Fehler)
	}
	if g := gelesen.Load(); g > k.mod("fabric-api").Size+(128<<10) {
		t.Errorf("es wurden %d Bytes gelesen (Größe %d)", g, k.mod("fabric-api").Size)
	}
	if got := namen(t, dir); len(got) != 0 {
		t.Errorf("Ordner nicht leer: %v", got)
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestAbbruchMittenImDownload(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	ctx, cancel := context.WithCancel(context.Background())
	teil := k.mod("fabric-api").Bytes[:100]
	h.Mitten = func(id string) io.Reader {
		sent := false
		return readerFunc(func(p []byte) (int, error) {
			if !sent {
				sent = true
				return copy(p, teil), nil
			}
			cancel() // der Nutzer bricht ab, während Daten fehlen
			return 0, ctx.Err()
		})
	}
	v := testVerwalter(h)
	dir := ordner(t)
	p, err := v.Planen(ctx, dir, "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := v.Anwenden(ctx, dir, "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}}, p.Signatur, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, erwartet Abbruch", err)
	}
	if got := namen(t, dir); len(got) != 0 {
		t.Errorf("Nach dem Abbruch liegt etwas im Ordner: %v", got)
	}
	for _, a := range res.Aktionen {
		if a.Ok {
			t.Errorf("Schritt als ok gemeldet: %+v", a)
		}
	}
	// Ein Abbruch wird nie wiederholt.
	if n := h.zaehler("fabric-api"); n != 1 {
		t.Errorf("%d Versuche nach Abbruch", n)
	}
}

func TestWiederholungMitBackoff(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	h.Fehler = func(id string, n int) error {
		if n < 3 {
			return errors.New("Netz weg")
		}
		return nil
	}
	v := NeuerVerwalter(h)
	var waits []time.Duration
	v.Schlaf = func(ctx context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	dir := ordner(t)
	_, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if err != nil || len(res.Fehler) != 0 {
		t.Fatalf("%v %v", err, res.Fehler)
	}
	if n := h.zaehler("fabric-api"); n != 3 {
		t.Errorf("Versuche = %d", n)
	}
	if len(waits) != 2 || waits[0] != time.Second || waits[1] != 3*time.Second {
		t.Errorf("Wartezeiten = %v", waits)
	}
	// Dauerhafte Fehler (404): kein zweiter Versuch.
	h2 := neuerHoler(k)
	h2.Fehler = func(id string, n int) error { return Dauerhaft(errors.New("HTTP 404")) }
	v2 := testVerwalter(h2)
	dir2 := ordner(t)
	_, res2, _ := fuehreAus(t, v2, dir2, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if len(res2.Fehler) != 1 || h2.zaehler("fabric-api") != 1 {
		t.Errorf("Fehler %v, Versuche %d", res2.Fehler, h2.zaehler("fabric-api"))
	}
	// Dauerhaft netzfehler: nach 3 Versuchen Schluss.
	h3 := neuerHoler(k)
	h3.Fehler = func(id string, n int) error { return errors.New("Netz weg") }
	v3 := testVerwalter(h3)
	_, res3, _ := fuehreAus(t, v3, ordner(t), k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if len(res3.Fehler) != 1 || h3.zaehler("fabric-api") != 3 {
		t.Errorf("Fehler %v, Versuche %d", res3.Fehler, h3.zaehler("fabric-api"))
	}
}

func TestNamenskonfliktBenenntEigeneDateiUm(t *testing.T) {
	k := standardKatalog(t)
	for _, vorhanden := range []string{"sodium-0.9.2.jar", "sodium-0.9.2.jar.disabled", "SODIUM-0.9.2.JAR"} {
		t.Run(vorhanden, func(t *testing.T) {
			h := neuerHoler(k)
			v := testVerwalter(h)
			dir := ordner(t)
			// Gleicher Name, anderer Inhalt, andere Mod: kein Mod-ID-Konflikt.
			fremd := jarBytes(t, "irgendwas", "9", "fremd")
			schreibe(t, dir, vorhanden, fremd)
			fremdHash := sha(fremd)

			p, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
			if err != nil || len(res.Fehler) != 0 {
				t.Fatalf("%v %v", err, res.Fehler)
			}
			var a Aktion
			for _, x := range p.Aktionen {
				if x.ID == "sodium" {
					a = x
				}
			}
			if !a.Umbenannt || a.Datei != "sodium-0.9.2_wanderwelt.jar" {
				t.Fatalf("Aktion: %+v", a)
			}
			if _, err := os.Stat(filepath.Join(dir, "sodium-0.9.2_wanderwelt.jar")); err != nil {
				t.Fatal(err)
			}
			// Das fremde Original ist unverändert.
			if h := hashDatei(t, filepath.Join(dir, vorhanden)); h != fremdHash {
				t.Errorf("Fremde Datei verändert")
			}
			z, _ := v.Lesen(context.Background(), dir, "26.2", k.Katalog())
			if e := z.von("sodium"); e.Status != StatusEigen || e.Datei != "sodium-0.9.2_wanderwelt.jar" {
				t.Errorf("sodium: %+v", e)
			}
		})
	}
}

func TestNamenskonfliktMehrfach(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	schreibe(t, dir, "sodium-0.9.2.jar", jarBytes(t, "a", "1", "1"))
	schreibe(t, dir, "sodium-0.9.2_wanderwelt.jar", jarBytes(t, "b", "1", "2"))
	p, _, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range p.Aktionen {
		if a.ID == "sodium" && a.Datei != "sodium-0.9.2_wanderwelt2.jar" {
			t.Errorf("Datei = %s", a.Datei)
		}
	}
}

func TestGleicherHashWirdMitgenutztUndNieAngefasst(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	v := testVerwalter(h)
	dir := ordner(t)
	// Der Nutzer hat Sodium schon, unter anderem Namen, mit demselben Inhalt.
	orig := schreibe(t, dir, "mein-sodium.jar", k.mod("sodium").Bytes)
	st0, _ := os.Stat(orig)

	p, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err != nil || len(res.Fehler) != 0 {
		t.Fatalf("%v %v", err, res.Fehler)
	}
	if got, want := arten(p), []string{"installieren:fabric-api", "mitnutzen:sodium"}; !gleichListe(got, want) {
		t.Fatalf("Plan = %v, erwartet %v", got, want)
	}
	if h.zaehler("sodium") != 0 {
		t.Errorf("Sodium wurde trotz vorhandener Datei geladen")
	}
	if got := ohneListe(namen(t, dir)); !gleichListe(got, []string{"fabric-api-0.161.0+26.2.jar", "mein-sodium.jar"}) {
		t.Fatalf("Ordner: %v", got)
	}
	z, _ := v.Lesen(context.Background(), dir, "26.2", k.Katalog())
	if e := z.von("sodium"); e.Status != StatusMitgenutzt || !e.An || e.Datei != "mein-sodium.jar" {
		t.Fatalf("sodium: %+v", e)
	}
	if l := LeseListe(dir).Liste.eintrag("sodium"); l == nil || l.Modus != ModusMitgenutzt || l.Datei != "mein-sodium.jar" {
		t.Fatalf("Listeneintrag: %+v", l)
	}

	// Haken weg: die mitgenutzte Datei wird NICHT ausgeschaltet.
	p2, res2, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if err != nil || len(res2.Fehler) != 0 {
		t.Fatalf("%v %v", err, res2.Fehler)
	}
	if !p2.Leer() {
		t.Fatalf("Plan = %v, erwartet leer", arten(p2))
	}
	// Auch „entfernen“ löscht sie nicht: der Eintrag wird nur vergessen.
	p3, res3, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}, Entfernen: []string{"sodium"}})
	if err != nil || len(res3.Fehler) != 0 {
		t.Fatalf("%v %v", err, res3.Fehler)
	}
	if got := arten(p3); !gleichListe(got, []string{"vergessen:sodium"}) {
		t.Fatalf("Plan = %v", got)
	}
	st1, err := os.Stat(orig)
	if err != nil {
		t.Fatalf("Original weg: %v", err)
	}
	if !st1.ModTime().Equal(st0.ModTime()) || st1.Size() != st0.Size() {
		t.Errorf("Original verändert")
	}
	if got := ohneListe(namen(t, dir)); !gleichListe(got, []string{"fabric-api-0.161.0+26.2.jar", "mein-sodium.jar"}) {
		t.Errorf("Ordner: %v", got)
	}
	if LeseListe(dir).Liste.eintrag("sodium") != nil {
		t.Errorf("Eintrag steht noch in der Liste")
	}
}

func TestMitgenutztAusgeschaltetWirdNichtEingeschaltet(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	// Eine mitgenutzte Datei, die der Nutzer später selbst ausgeschaltet hat.
	schreibe(t, dir, "mein-sodium.jar", k.mod("sodium").Bytes)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err := os.Rename(filepath.Join(dir, "mein-sodium.jar"), filepath.Join(dir, "mein-sodium.jar.disabled")); err != nil {
		t.Fatal(err)
	}
	p, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err != nil || len(res.Fehler) != 0 {
		t.Fatal(err, res.Fehler)
	}
	if len(p.Aktionen) != 0 || len(p.Konflikte) != 1 || p.Konflikte[0].Art != "vom_nutzer_ausgeschaltet" {
		t.Fatalf("Plan: %v, Konflikte %+v", arten(p), p.Konflikte)
	}
	if _, err := os.Stat(filepath.Join(dir, "mein-sodium.jar.disabled")); err != nil {
		t.Errorf("Datei des Nutzers wurde angefasst: %v", err)
	}
}

func TestAndereVersionDerselbenModLegtNichtsDazu(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	v := testVerwalter(h)
	dir := ordner(t)
	alt := jarBytes(t, "sodium", "0.5.0", "alt")
	schreibe(t, dir, "sodium-alt.jar", alt)

	p, res, err := fuehreAus(t, v, dir, k, Bedingungen{NVIDIA: true}, Auswahl{Gewaehlt: []string{"nvidium"}})
	if err != nil || len(res.Fehler) != 0 {
		t.Fatalf("%v %v", err, res.Fehler)
	}
	if got := arten(p); !gleichListe(got, []string{"installieren:fabric-api", "installieren:nvidium"}) {
		t.Fatalf("Plan = %v", got)
	}
	if len(p.Konflikte) != 1 || p.Konflikte[0].Art != "andere_version" || !strings.Contains(p.Konflikte[0].Text, "v0.5.0") {
		t.Fatalf("Konflikte: %+v", p.Konflikte)
	}
	if len(p.Warnungen) != 1 || !strings.Contains(p.Warnungen[0], "älter") {
		t.Errorf("Warnungen: %v", p.Warnungen)
	}
	if h.zaehler("sodium") != 0 {
		t.Errorf("Sodium wurde trotz anderer Version geladen")
	}
	if hashDatei(t, filepath.Join(dir, "sodium-alt.jar")) != sha(alt) {
		t.Errorf("fremde Datei verändert")
	}
	z, _ := v.Lesen(context.Background(), dir, "26.2", k.Katalog())
	if e := z.von("sodium"); e.Status != StatusAndereVersion || e.Version != "0.5.0" {
		t.Errorf("sodium: %+v", e)
	}
	// Auch Ausschalten/Entfernen des Katalogeintrags rührt sie nie an.
	p2, _, _ := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Entfernen: []string{"sodium"}})
	for _, a := range p2.Aktionen {
		if a.ID == "sodium" {
			t.Errorf("Aktion für fremde Version: %+v", a)
		}
	}
}

func TestZweiFremdeJarsDerselbenModWarnen(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	schreibe(t, dir, "a.jar", jarBytes(t, "sodium", "0.5.0", "a"))
	schreibe(t, dir, "b.jar", jarBytes(t, "sodium", "0.6.0", "b"))
	z, err := v.Lesen(context.Background(), dir, "26.2", k.Katalog())
	if err != nil {
		t.Fatal(err)
	}
	e := z.von("sodium")
	if e.Status != StatusAndereVersion || len(e.Weitere) != 1 || !strings.Contains(e.Warnung, "zwei Jars") {
		t.Errorf("sodium: %+v", e)
	}
}

func TestAusUndEinschalten(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	fremd := schreibe(t, dir, "fremd.jar", jarBytes(t, "fremd", "1", "x"))
	fuehreAus(t, v, dir, k, Bedingungen{NVIDIA: true}, Auswahl{Gewaehlt: []string{"nvidium", "lodsync"}})
	alle := namen(t, dir)
	if len(ohneListe(alle)) != 6 { // fremd + fabric-api, sodium, nvidium, distanthorizons, lodsync
		t.Fatalf("Ordner: %v", alle)
	}

	// Alles abwählen: ausschalten, Abhängige zuerst.
	p, res, err := fuehreAus(t, v, dir, k, Bedingungen{NVIDIA: true}, Auswahl{})
	if err != nil || len(res.Fehler) != 0 {
		t.Fatalf("%v %v", err, res.Fehler)
	}
	got := arten(p)
	pos := func(s string) int {
		for i, x := range got {
			if x == s {
				return i
			}
		}
		return -1
	}
	if len(got) != 5 || !(pos("ausschalten:nvidium") < pos("ausschalten:sodium") && pos("ausschalten:sodium") < pos("ausschalten:fabric-api") &&
		pos("ausschalten:lodsync") < pos("ausschalten:distanthorizons")) {
		t.Fatalf("Plan = %v", got)
	}
	for _, n := range ohneListe(namen(t, dir)) {
		if n != "fremd.jar" && !strings.HasSuffix(n, ".jar.disabled") {
			t.Errorf("nicht ausgeschaltet: %s", n)
		}
	}
	if _, err := os.Stat(fremd); err != nil {
		t.Errorf("fremde Datei weg")
	}
	z, _ := v.Lesen(context.Background(), dir, "26.2", k.Katalog())
	if e := z.von("sodium"); e.Status != StatusEigen || e.An || !strings.HasSuffix(e.Datei, ".jar.disabled") {
		t.Errorf("sodium: %+v", e)
	}
	// Erneut abwählen: nichts zu tun (und nichts wird gelöscht).
	if p2, _, _ := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{}); !p2.Leer() {
		t.Errorf("Plan = %v", arten(p2))
	}

	// Wieder einschalten (nur Sodium samt Fabric API): ohne Download.
	h := v.Holer.(*fakeHoler)
	p3, res3, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err != nil || len(res3.Fehler) != 0 {
		t.Fatalf("%v %v", err, res3.Fehler)
	}
	if got := arten(p3); !gleichListe(got, []string{"einschalten:fabric-api", "einschalten:sodium"}) {
		t.Fatalf("Plan = %v", got)
	}
	if n := h.zaehler("sodium"); n != 1 {
		t.Errorf("Sodium wurde %d mal geladen", n)
	}
	z, _ = v.Lesen(context.Background(), dir, "26.2", k.Katalog())
	if e := z.von("sodium"); !e.An || e.Status != StatusEigen {
		t.Errorf("sodium: %+v", e)
	}
	if e := z.von("nvidium"); e.An {
		t.Errorf("nvidium: %+v", e)
	}
}

func TestEntfernenNurEigeneUndNurMitPassendemHash(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	fremd := schreibe(t, dir, "fremd.jar", jarBytes(t, "fremd", "1", "x"))
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})

	// Der Nutzer hat die Datei verändert: Wanderwelt löscht sie nicht.
	sod := filepath.Join(dir, "sodium-0.9.2.jar")
	orig, _ := os.ReadFile(sod)
	os.WriteFile(sod, append(orig, 1), 0o644)
	_, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}, Entfernen: []string{"sodium"}})
	if err != nil {
		t.Fatal(err)
	}
	// Verändert: gilt nicht mehr als eigen (Status andere Version), kein Plan-Schritt, nichts gelöscht.
	if len(res.Fehler) != 0 {
		t.Errorf("Fehler: %v", res.Fehler)
	}
	if _, err := os.Stat(sod); err != nil {
		t.Fatalf("veränderte Datei wurde gelöscht")
	}
	os.WriteFile(sod, orig, 0o644) // zurück

	_, res, err = fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}, Entfernen: []string{"sodium"}})
	if err != nil || len(res.Fehler) != 0 {
		t.Fatalf("%v %v", err, res.Fehler)
	}
	if _, err := os.Stat(sod); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("eigene Datei noch da")
	}
	if got := ohneListe(namen(t, dir)); !gleichListe(got, []string{"fabric-api-0.161.0+26.2.jar", "fremd.jar"}) {
		t.Errorf("Ordner: %v", got)
	}
	if _, err := os.Stat(fremd); err != nil {
		t.Errorf("fremde Datei weg")
	}
	if LeseListe(dir).Liste.eintrag("sodium") != nil {
		t.Errorf("Eintrag noch in der Liste")
	}
	// Entfernen einer Mod, die gewählt ist, wird abgelehnt.
	p, _ := v.Planen(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}, Entfernen: []string{"sodium"}})
	for _, a := range p.Aktionen {
		if a.Art == AktionEntfernen {
			t.Errorf("gewählte Mod wird entfernt: %+v", a)
		}
	}
}

func TestEntfernenEinerAusgeschaltetenDatei(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{})
	if got := ohneListe(namen(t, dir)); !gleichListe(got, []string{"fabric-api-0.161.0+26.2.jar.disabled"}) {
		t.Fatalf("Ordner: %v", got)
	}
	_, res, _ := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Entfernen: []string{"fabric-api"}})
	if len(res.Fehler) != 0 {
		t.Fatal(res.Fehler)
	}
	if got := ohneListe(namen(t, dir)); len(got) != 0 {
		t.Errorf("Ordner: %v", got)
	}
}

func TestUpdate(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	v := testVerwalter(h)
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	z, _ := v.Lesen(context.Background(), dir, "26.2", k.Katalog())
	if e := z.von("sodium"); e.Status != StatusEigen {
		t.Fatalf("sodium: %+v", e)
	}

	// Der Katalog nennt eine neue Version.
	neu := neueMod(t, "sodium", "sodium", "0.9.3", "fabric-api")
	k2 := standardKatalog(t)
	k2.Mods[1] = neu
	h.k = k2
	z, _ = v.Lesen(context.Background(), dir, "26.2", k2.Katalog())
	if e := z.von("sodium"); e.Status != StatusUpdate || e.Version != "0.9.2" {
		t.Fatalf("sodium: %+v", e)
	}
	p, res, err := fuehreAus(t, v, dir, k2, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err != nil || len(res.Fehler) != 0 {
		t.Fatalf("%v %v", err, res.Fehler)
	}
	if got := arten(p); !gleichListe(got, []string{"aktualisieren:sodium"}) {
		t.Fatalf("Plan = %v", got)
	}
	if got := ohneListe(namen(t, dir)); !gleichListe(got, []string{"fabric-api-0.161.0+26.2.jar", "sodium-0.9.3.jar"}) {
		t.Fatalf("Ordner: %v", got)
	}
	z, _ = v.Lesen(context.Background(), dir, "26.2", k2.Katalog())
	if e := z.von("sodium"); e.Status != StatusEigen || e.Version != "0.9.3" {
		t.Errorf("sodium: %+v", e)
	}
}

func TestUpdateMitGesperrterAlterDatei(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	v := testVerwalter(h)
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	k2 := standardKatalog(t)
	k2.Mods[1] = neueMod(t, "sodium", "sodium", "0.9.3", "fabric-api")
	h.k = k2
	v.Remove = func(p string) error {
		if strings.Contains(p, "sodium-0.9.2") {
			return &fs.PathError{Op: "remove", Path: p, Err: ErrGesperrt}
		}
		return os.Remove(p)
	}
	_, res, err := fuehreAus(t, v, dir, k2, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Aktionen) != 1 || !res.Aktionen[0].Gesperrt || len(res.Fehler) != 0 {
		t.Fatalf("Ergebnis: %+v", res)
	}
	// Alte Datei bleibt, die neue wurde nicht daneben gelegt (zwei Jars derselben Mod starten nicht).
	if got := ohneListe(namen(t, dir)); !gleichListe(got, []string{"fabric-api-0.161.0+26.2.jar", "sodium-0.9.2.jar"}) {
		t.Fatalf("Ordner: %v", got)
	}
	z, _ := v.Lesen(context.Background(), dir, "26.2", k2.Katalog())
	if e := z.von("sodium"); e.Status != StatusUpdate {
		t.Errorf("sodium: %+v", e)
	}
}

func TestGesperrteDateiWirdGemerktUndSpaeterAngewendet(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api", "sodium"}})

	gesperrt := true
	v.Rename = func(alt, neu string) error {
		if gesperrt && strings.HasSuffix(alt, "sodium-0.9.2.jar") {
			return &fs.PathError{Op: "rename", Path: alt, Err: ErrGesperrt}
		}
		return os.Rename(alt, neu)
	}
	_, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Aktionen) != 1 || !res.Aktionen[0].Gesperrt || len(res.Fehler) != 0 {
		t.Fatalf("Ergebnis: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "sodium-0.9.2.jar")); err != nil {
		t.Fatalf("Datei muss unverändert bleiben: %v", err)
	}
	z, _ := v.Lesen(context.Background(), dir, "26.2", k.Katalog())
	if e := z.von("sodium"); e.Ausstehend != AktionAusschalten || !e.An {
		t.Fatalf("sodium: %+v", e)
	}
	if len(z.Ausstehend) != 1 {
		t.Fatalf("Ausstehend: %+v", z.Ausstehend)
	}
	// Noch gesperrt: bleibt gemerkt.
	if out := v.AusstehendeAnwenden(dir); len(out) != 1 || !out[0].Gesperrt {
		t.Fatalf("AusstehendeAnwenden: %+v", out)
	}
	if len(LeseListe(dir).Liste.Ausstehend) != 1 {
		t.Fatalf("Gemerktes verloren")
	}
	// Minecraft beendet: wird angewendet.
	gesperrt = false
	out := v.AusstehendeAnwenden(dir)
	if len(out) != 1 || !out[0].Ok {
		t.Fatalf("AusstehendeAnwenden: %+v", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "sodium-0.9.2.jar.disabled")); err != nil {
		t.Fatalf("nicht ausgeschaltet: %v", err)
	}
	if len(LeseListe(dir).Liste.Ausstehend) != 0 {
		t.Errorf("Gemerktes bleibt stehen")
	}
	// Ein drittes Mal: nichts zu tun.
	if out := v.AusstehendeAnwenden(dir); len(out) != 0 {
		t.Errorf("AusstehendeAnwenden: %+v", out)
	}
}

func TestGesperrtesEntfernenWirdGemerkt(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	gesperrt := true
	v.Remove = func(p string) error {
		if gesperrt {
			return &fs.PathError{Op: "remove", Path: p, Err: ErrGesperrt}
		}
		return os.Remove(p)
	}
	_, res, _ := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Entfernen: []string{"fabric-api"}})
	if len(res.Aktionen) != 1 || !res.Aktionen[0].Gesperrt {
		t.Fatalf("Ergebnis: %+v", res)
	}
	gesperrt = false
	if out := v.AusstehendeAnwenden(dir); len(out) != 1 || !out[0].Ok {
		t.Fatalf("AusstehendeAnwenden: %+v", out)
	}
	if got := ohneListe(namen(t, dir)); len(got) != 0 {
		t.Errorf("Ordner: %v", got)
	}
	if LeseListe(dir).Liste.eintrag("fabric-api") != nil {
		t.Errorf("Eintrag steht noch in der Liste")
	}
}

func TestPlanGeaendertWirdAbgelehnt(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	v := testVerwalter(h)
	dir := ordner(t)
	ausw := Auswahl{Gewaehlt: []string{"sodium"}}
	p, err := v.Planen(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, ausw)
	if err != nil {
		t.Fatal(err)
	}
	// Nach der Rückfrage legt jemand eine Datei mit dem Zielnamen an.
	schreibe(t, dir, "sodium-0.9.2.jar", jarBytes(t, "x", "1", "y"))
	_, err = v.Anwenden(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, ausw, p.Signatur, nil)
	if !errors.Is(err, ErrPlanGeaendert) {
		t.Fatalf("err = %v", err)
	}
	if h.zaehler("sodium") != 0 || h.zaehler("fabric-api") != 0 {
		t.Errorf("trotz geänderter Lage geladen")
	}
	if _, err := v.Anwenden(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, ausw, "unsinn", nil); !errors.Is(err, ErrPlanGeaendert) {
		t.Errorf("falsche Signatur: %v", err)
	}
}

func TestNurEineAenderungZugleich(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	frei, begonnen := make(chan struct{}), make(chan struct{}, 1)
	h.Fehler = func(id string, n int) error {
		select {
		case begonnen <- struct{}{}:
		default:
		}
		<-frei
		return nil
	}
	v := testVerwalter(h)
	dir := ordner(t)
	ausw := Auswahl{Gewaehlt: []string{"fabric-api"}}
	p, _ := v.Planen(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, ausw)
	done := make(chan error, 1)
	go func() {
		_, err := v.Anwenden(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, ausw, p.Signatur, nil)
		done <- err
	}()
	<-begonnen
	if _, err := v.Anwenden(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, ausw, p.Signatur, nil); !errors.Is(err, ErrBeschaeftigt) {
		t.Errorf("zweites Anwenden: %v", err)
	}
	if out := v.AusstehendeAnwenden(dir); out != nil {
		t.Errorf("Ausstehende während der Änderung: %v", out)
	}
	close(frei)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestBedingungNvidia(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	for name, c := range map[string]struct {
		bed  Bedingungen
		geht bool
	}{
		"keine NVIDIA": {Bedingungen{}, false},
		"NVIDIA":       {Bedingungen{NVIDIA: true}, true},
		"unbekannt":    {Bedingungen{Unbekannt: true}, true},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := v.Planen(context.Background(), ordner(t), "26.2", k.Katalog(), c.bed, Auswahl{Gewaehlt: []string{"nvidium"}})
			if err != nil {
				t.Fatal(err)
			}
			hat := false
			for _, a := range p.Aktionen {
				hat = hat || a.ID == "nvidium"
			}
			if hat != c.geht {
				t.Errorf("Plan %v, Konflikte %+v", arten(p), p.Konflikte)
			}
			if !c.geht && (len(p.Konflikte) != 1 || p.Konflikte[0].Art != "bedingung") {
				t.Errorf("Konflikte %+v", p.Konflikte)
			}
		})
	}
}

func TestUnbekannteIDIstFehler(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	for _, ausw := range []Auswahl{{Gewaehlt: []string{"gibtsnicht"}}, {Entfernen: []string{"../x"}}} {
		if _, err := v.Planen(context.Background(), ordner(t), "26.2", k.Katalog(), Bedingungen{}, ausw); err == nil {
			t.Errorf("%+v: kein Fehler", ausw)
		}
	}
}

func TestNichtVerfuegbar(t *testing.T) {
	k := standardKatalog(t)
	k.mod("lodsync").SHA512 = "" // Rückfall-Katalog: der Koordinator nennt ihn noch nicht
	v := testVerwalter(neuerHoler(k))
	z, err := v.Lesen(context.Background(), ordner(t), "26.2", k.Katalog())
	if err != nil {
		t.Fatal(err)
	}
	if e := z.von("lodsync"); e.Status != StatusNichtVerfuegbar || !strings.Contains(e.Grund, "bis der Koordinator ihn nennt") {
		t.Errorf("lodsync: %+v", e)
	}
	p, err := v.Planen(context.Background(), ordner(t), "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"lodsync"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range p.Aktionen {
		if a.ID == "lodsync" {
			t.Errorf("nicht verfügbarer Eintrag im Plan: %+v", a)
		}
	}
	if len(p.Konflikte) != 1 || p.Konflikte[0].Art != "nicht_verfuegbar" {
		t.Errorf("Konflikte: %+v", p.Konflikte)
	}
	// Andere Minecraft-Version.
	z, _ = v.Lesen(context.Background(), ordner(t), "26.3", k.Katalog())
	if e := z.von("sodium"); e.Status != StatusNichtVerfuegbar || !strings.Contains(e.Grund, "26.2") {
		t.Errorf("sodium unter 26.3: %+v", e)
	}
}

func TestTempReste(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	alt := schreibe(t, dir, ".wanderwelt-alt.tmp", []byte("x"))
	neu := schreibe(t, dir, ".wanderwelt-neu.tmp", []byte("x"))
	fremd := schreibe(t, dir, ".wanderwelt-foo.jar", []byte("x"))
	fremd2 := schreibe(t, dir, "meine.tmp", []byte("x"))
	vor := time.Now().Add(-48 * time.Hour)
	os.Chtimes(alt, vor, vor)
	os.Chtimes(fremd, vor, vor)
	os.Chtimes(fremd2, vor, vor)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	for _, c := range []struct {
		p      string
		bleibt bool
	}{{alt, false}, {neu, true}, {fremd, true}, {fremd2, true}} {
		_, err := os.Stat(c.p)
		if (err == nil) != c.bleibt {
			t.Errorf("%s: bleibt=%v, err=%v", filepath.Base(c.p), c.bleibt, err)
		}
	}
}

func TestOrdnerWirdAngelegtWennElternordnerDa(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	eltern := t.TempDir()
	dir := filepath.Join(eltern, "mods")
	p, res, err := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if err != nil || len(res.Fehler) != 0 {
		t.Fatalf("%v %v", err, res)
	}
	if !p.OrdnerAnlegen {
		t.Errorf("OrdnerAnlegen nicht gesetzt")
	}
	if got := ohneListe(namen(t, dir)); len(got) != 1 {
		t.Errorf("Ordner: %v", got)
	}
	// Fehlt auch der Elternordner: Fehler, nichts wird angelegt.
	tief := filepath.Join(eltern, "a", "b", "mods")
	p, err = v.Planen(context.Background(), tief, "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Anwenden(context.Background(), tief, "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}}, p.Signatur, nil); !errors.Is(err, ErrOrdner) {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(eltern, "a")); err == nil {
		t.Errorf("Elternordner wurde angelegt")
	}
}

func TestFortschritt(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	ausw := Auswahl{Gewaehlt: []string{"sodium"}}
	p, _ := v.Planen(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, ausw)
	var last Fortschritt
	n := 0
	v.Anwenden(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, ausw, p.Signatur, func(f Fortschritt) { last = f; n++ })
	if last.Schritt != 2 || last.Schritte != 2 || last.Bytes != k.mod("sodium").Size || last.Gesamt != k.mod("sodium").Size {
		t.Errorf("letzter Fortschritt: %+v", last)
	}
	if n < 4 {
		t.Errorf("nur %d Meldungen", n)
	}
}

func TestJarMitFalscherModID(t *testing.T) {
	// Der Katalog sagt „sodium“, die (richtig gehashte) Datei ist eine andere Mod.
	k := standardKatalog(t)
	falsch := jarBytes(t, "andere-mod", "1", "x")
	sod := k.mod("sodium")
	sod.Bytes, sod.SHA512, sod.Size = falsch, sha(falsch), int64(len(falsch))
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	_, res, _ := fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	if len(res.Fehler) == 0 || !strings.Contains(strings.Join(res.Fehler, "|"), "enthält die Mod") {
		t.Errorf("Fehler: %v", res.Fehler)
	}
	if got := ohneListe(namen(t, dir)); len(got) != 0 && len(got) != 1 { // höchstens die Fabric API
		t.Errorf("Ordner: %v", got)
	}
	for _, n := range namen(t, dir) {
		if strings.Contains(n, "sodium") {
			t.Errorf("Datei %s", n)
		}
	}
}

func TestKeinHolerIstEinFehlerKeinAbsturz(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(nil)
	_, res, err := fuehreAus(t, v, ordner(t), k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if err != nil || len(res.Fehler) != 1 {
		t.Fatalf("%v %v", err, res)
	}
}

// Alle Schreibwege bleiben im Mods-Ordner: ein bösartiger Katalogname wird
// schon vom Plan abgelehnt.
func TestPfadtricksImKatalogWerdenNieGeschrieben(t *testing.T) {
	bose := []string{
		"https://cdn.modrinth.com/data/a/versions/b/..%2F..%2Fevil.jar",
		"https://cdn.modrinth.com/data/a/versions/b/a b.jar",
		"https://cdn.modrinth.com/data/a/versions/b/ä.jar",
		"https://cdn.modrinth.com/data/a/versions/b/x.jar%00.txt",
		"https://cdn.modrinth.com/data/a/versions/b/..jar",
		"https://cdn.modrinth.com/data/a/versions/b/C%3Aevil.jar",
		"https://cdn.modrinth.com/data/a/versions/b/a%5Cb.jar",
		"https://cdn.modrinth.com/data/a/versions/b/%2E%2E/x.jar",
		"https://cdn.modrinth.com/data/a/versions/b/x.exe",
		"wanderwelt:../x.jar",
		"wanderwelt:C:x.jar",
		"wanderwelt:x/y.jar",
	}
	for _, url := range bose {
		k := standardKatalog(t)
		k.mod("fabric-api").URL = url
		v := testVerwalter(neuerHoler(k))
		dir := ordner(t)
		eltern := filepath.Dir(dir)
		p, err := v.Planen(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Aktionen) != 0 {
			t.Errorf("%s: Plan = %v", url, arten(p))
		}
		if got := namen(t, eltern); !gleichListe(got, []string{"mods"}) {
			t.Errorf("%s: etwas außerhalb: %v", url, got)
		}
	}
}

func TestListeNachAnwendenIstAtomarGeschrieben(t *testing.T) {
	k := standardKatalog(t)
	v := testVerwalter(neuerHoler(k))
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"sodium"}})
	for _, n := range namen(t, dir) {
		if strings.HasPrefix(n, TempVorsatz) && strings.HasSuffix(n, TempNachsatz) {
			t.Errorf("Temp-Rest %s", n)
		}
	}
	// Schlägt das Schreiben der Liste fehl, bleibt keine Waise zurück.
	v2 := testVerwalter(neuerHoler(k))
	dir2 := ordner(t)
	v2.Rename = func(alt, neu string) error {
		if strings.HasSuffix(neu, ListeName) {
			return errors.New("Platte voll")
		}
		return os.Rename(alt, neu)
	}
	_, res, _ := fuehreAus(t, v2, dir2, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if len(res.Fehler) != 1 {
		t.Fatalf("Fehler: %v", res.Fehler)
	}
	if got := namen(t, dir2); len(got) != 0 {
		t.Errorf("Waise/Rest im Ordner: %v", got)
	}
}

func TestUpdatePlanEntferntAlteDateiErstNachPruefung(t *testing.T) {
	// Ist der Download fehlerhaft, bleibt die alte (funktionierende) Version.
	k := standardKatalog(t)
	h := neuerHoler(k)
	v := testVerwalter(h)
	dir := ordner(t)
	fuehreAus(t, v, dir, k, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	k2 := standardKatalog(t)
	k2.Mods[0] = neueMod(t, "fabric-api", "fabric-api", "0.162.0+26.2")
	h.k = k2
	falsch := append([]byte(nil), k2.Mods[0].Bytes...)
	falsch[10] ^= 1
	h.Ueber = map[string][]byte{"fabric-api": falsch}
	_, res, _ := fuehreAus(t, v, dir, k2, Bedingungen{}, Auswahl{Gewaehlt: []string{"fabric-api"}})
	if len(res.Fehler) != 1 {
		t.Fatalf("Fehler: %v", res.Fehler)
	}
	if got := ohneListe(namen(t, dir)); !gleichListe(got, []string{"fabric-api-0.161.0+26.2.jar"}) {
		t.Errorf("Ordner: %v", got)
	}
	z, _ := v.Lesen(context.Background(), dir, "26.2", k2.Katalog())
	if e := z.von("fabric-api"); e.Status != StatusUpdate {
		t.Errorf("fabric-api: %+v", e)
	}
}

var _ = api.KategorieKern

// Taucht die Zieldatei erst während des Downloads auf (etwa weil der Nutzer
// sie anlegt), wird sie nie überschrieben: der Schritt scheitert, die Datei
// bleibt, nichts Halbes liegt herum.
func TestZielEntstehtWaehrendDesDownloads(t *testing.T) {
	k := standardKatalog(t)
	h := neuerHoler(k)
	dir := ordner(t)
	fremd := jarBytes(t, "irgendwas", "1", "vom-nutzer")
	h.Fehler = func(id string, n int) error {
		if id == "fabric-api" {
			os.WriteFile(filepath.Join(dir, "fabric-api-0.161.0+26.2.jar"), fremd, 0o644)
		}
		return nil
	}
	v := testVerwalter(h)
	ausw := Auswahl{Gewaehlt: []string{"sodium"}}
	p, _ := v.Planen(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, ausw)
	res, err := v.Anwenden(context.Background(), dir, "26.2", k.Katalog(), Bedingungen{}, ausw, p.Signatur, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Fehler) == 0 {
		t.Fatalf("kein Fehler gemeldet: %+v", res)
	}
	if hashDatei(t, filepath.Join(dir, "fabric-api-0.161.0+26.2.jar")) != sha(fremd) {
		t.Errorf("Datei des Nutzers wurde überschrieben")
	}
	for _, n := range namen(t, dir) {
		if strings.HasSuffix(n, TempNachsatz) && n != ListeName {
			t.Errorf("Temp-Rest %s", n)
		}
	}
	if got := ohneListe(namen(t, dir)); !gleichListe(got, []string{"fabric-api-0.161.0+26.2.jar"}) {
		t.Errorf("Ordner: %v (Sodium darf ohne Fabric API nicht installiert werden)", got)
	}
	if LeseListe(dir).Liste.eintrag("fabric-api") != nil {
		t.Errorf("Listeneintrag für eine fremde Datei")
	}
}
