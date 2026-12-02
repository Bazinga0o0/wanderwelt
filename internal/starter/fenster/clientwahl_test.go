package fenster

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"gioui.org/io/key"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// ---- Beispieldaten ----

func beispielClientErkennung(std, mod, laby *fensterapi.ClientLauncher) *fensterapi.ClientErkennung {
	e := &fensterapi.ClientErkennung{Zielversion: "26.2", Stand: time.Now()}
	for _, l := range []struct {
		id string
		l  *fensterapi.ClientLauncher
	}{{"standard", std}, {"modrinth", mod}, {"laby", laby}} {
		if l.l == nil {
			e.Launcher = append(e.Launcher, fensterapi.ClientLauncher{Launcher: l.id})
			continue
		}
		c := *l.l
		c.Launcher = l.id
		e.Launcher = append(e.Launcher, c)
	}
	return e
}

func beispielStandardLauncher() *fensterapi.ClientLauncher {
	return &fensterapi.ClientLauncher{Gefunden: true, Profile: []fensterapi.ClientProfil{
		{ID: "wanderwelt", Name: "wanderwelt", MCVersion: "26.2", Loader: "fabric", Geteilt: true, Kompatibel: true,
			ModsOrdner: `C:\Users\Lukas\AppData\Roaming\.minecraft\mods`},
		{ID: "latest-release", Name: "Neueste Version", Loader: "vanilla", Geteilt: true,
			Grund: "Loader: Vanilla, Version unbekannt (latest-release)", ModsOrdner: `C:\Users\Lukas\AppData\Roaming\.minecraft\mods`},
		{ID: "redstone", Name: "Redstone-Test", MCVersion: "1.21.4", Loader: "fabric",
			Grund: "Minecraft 1.21.4 statt 26.2", ModsOrdner: `D:\Spiele\Minecraft\Redstone-Test\mods`},
	}}
}

func beispielModrinthLauncher() *fensterapi.ClientLauncher {
	return &fensterapi.ClientLauncher{Gefunden: true, Profile: []fensterapi.ClientProfil{
		{ID: "wanderwelt-fabric", Name: "Wanderwelt Fabric 26.2", MCVersion: "26.2", Loader: "fabric", Kompatibel: true,
			ModsOrdner: `C:\Users\Lukas\AppData\Roaming\ModrinthApp\profiles\Wanderwelt Fabric 26.2\mods`},
		{ID: "vanilla", Name: "Vanilla 26.2", MCVersion: "26.2", Loader: "vanilla", Grund: "Loader: Vanilla",
			ModsOrdner: `C:\Users\Lukas\AppData\Roaming\ModrinthApp\profiles\Vanilla 26.2\mods`},
		{ID: "lang", Name: "Ein Profil mit einem sehr langen Namen, der umbrechen muss, damit man sieht, wie das aussieht", MCVersion: "26.2",
			Loader: "fabric", Kompatibel: true,
			ModsOrdner: `C:\Users\Lukas\AppData\Roaming\ModrinthApp\profiles\Ein Profil mit einem sehr langen Namen\unterordner\noch ein Ordner\mods`},
	}}
}

func beispielLabyLauncher() *fensterapi.ClientLauncher {
	return &fensterapi.ClientLauncher{Gefunden: true, Profile: []fensterapi.ClientProfil{
		{ID: "default", Name: "Standardinstanz", MCVersion: "26.2", Loader: "fabric", Geteilt: true, Kompatibel: true,
			ModsOrdner: `C:\Users\Lukas\AppData\Roaming\.minecraft\labymod-neo\fabric\26.2\mods`,
			Hinweis:    "Der Mods-Ordner ist aus dem Launcher-Code abgeleitet und noch nicht bestätigt."},
	}}
}

type beispielClientWahl struct {
	name   string
	z      *fensterapi.Zustand
	d      clientDaten
	vorher func(u *oberflaeche, jetzt time.Time)
}

// beispielClientWahlen: die Zustände des Reiters Einstellungen › Client.
func beispielClientWahlen(jetzt time.Time) []beispielClientWahl {
	z := func(w fensterapi.ClientWahl) *fensterapi.Zustand {
		zz := beispielZustand(jetzt, false, false)
		zz.ClientWahl = w
		return zz
	}
	alle := beispielClientErkennung(beispielStandardLauncher(), beispielModrinthLauncher(), beispielLabyLauncher())
	gut := fensterapi.ClientWahl{Launcher: "standard", ProfilID: "wanderwelt", ProfilName: "wanderwelt",
		ModsOrdner: `C:\Users\Lukas\AppData\Roaming\.minecraft\mods`, Pruefung: fensterapi.ClientPruefungOK}
	mitErk := func(e *fensterapi.ClientErkennung) clientDaten { return clientDaten{e: e, ab: jetzt} }

	nurModrinth := beispielClientErkennung(nil, beispielModrinthLauncher(), nil)
	fabricFehlt := beispielClientErkennung(&fensterapi.ClientLauncher{Gefunden: true, FabricFehlt: true,
		Hinweis: "Fabric für 26.2 fehlt",
		Profile: []fensterapi.ClientProfil{
			{ID: "latest-release", Name: "Neueste Version", Loader: "vanilla", Geteilt: true, Grund: "Loader: Vanilla, Version unbekannt (latest-release)",
				ModsOrdner: `C:\Users\Lukas\AppData\Roaming\.minecraft\mods`},
		}}, nil, nil)

	return []beispielClientWahl{
		{name: "wahl", z: z(gut), d: mitErk(alle)},
		{name: "wahl-ohne", z: z(fensterapi.ClientWahl{}), d: mitErk(alle)},
		{name: "wahl-modrinth", z: z(fensterapi.ClientWahl{Launcher: "modrinth", ProfilID: "lang", ProfilName: "Ein Profil mit einem sehr langen Namen",
			ModsOrdner: `C:\Users\Lukas\AppData\Roaming\ModrinthApp\profiles\Ein Profil mit einem sehr langen Namen\unterordner\noch ein Ordner\mods`,
			Pruefung:   fensterapi.ClientPruefungOK}), d: mitErk(alle)},
		{name: "wahl-laby", z: z(fensterapi.ClientWahl{Launcher: "laby", ProfilID: "default", ProfilName: "Standardinstanz",
			ModsOrdner: `C:\Users\Lukas\AppData\Roaming\.minecraft\labymod-neo\fabric\26.2\mods`, Pruefung: fensterapi.ClientPruefungOK}), d: mitErk(alle)},
		{name: "wahl-nur-launcher", z: z(fensterapi.ClientWahl{Launcher: "modrinth"}), d: mitErk(alle)},
		{name: "wahl-nur-modrinth", z: z(fensterapi.ClientWahl{}), d: mitErk(nurModrinth)},
		{name: "wahl-fabric-fehlt", z: z(fensterapi.ClientWahl{Launcher: "standard"}), d: mitErk(fabricFehlt)},
		{name: "wahl-fabric-fehlt-unten", z: z(fensterapi.ClientWahl{Launcher: "standard"}), d: mitErk(fabricFehlt),
			vorher: func(u *oberflaeche, _ time.Time) { u.client.liste.Position.Offset = 400 }},
		{name: "wahl-unten", z: z(gut), d: mitErk(alle),
			vorher: func(u *oberflaeche, _ time.Time) { u.client.liste.Position.Offset = 400 }},
		{name: "wahl-modrinth-unten", z: z(fensterapi.ClientWahl{Launcher: "modrinth", ProfilID: "lang", ProfilName: "Ein Profil mit einem sehr langen Namen",
			ModsOrdner: `C:\Users\Lukas\AppData\Roaming\ModrinthApp\profiles\Ein Profil mit einem sehr langen Namen\unterordner\noch ein Ordner\mods`,
			Pruefung:   fensterapi.ClientPruefungOK}), d: mitErk(alle),
			vorher: func(u *oberflaeche, _ time.Time) { u.client.liste.Position.Offset = 400 }},
		{name: "wahl-fabric-rueckfrage", z: z(fensterapi.ClientWahl{Launcher: "standard"}), d: mitErk(fabricFehlt),
			vorher: func(u *oberflaeche, _ time.Time) {
				u.client.wahl.fabricFragen(u, schnappschuss{client: mitErk(fabricFehlt)})
			}},
		{name: "wahl-fabric-installiert", z: z(gut), d: mitErk(alle), vorher: func(u *oberflaeche, _ time.Time) {
			u.client.wahl.fabricErfolg = "Fabric ist eingerichtet (fabric-loader-0.20.1-26.2). Der Minecraft-Launcher lädt beim ersten Start des Profils die Bibliotheken; war er schon offen, starte ihn einmal neu."
		}},
		{name: "wahl-fabric-fehler", z: z(fensterapi.ClientWahl{Launcher: "standard"}), d: mitErk(fabricFehlt), vorher: func(u *oberflaeche, _ time.Time) {
			u.client.wahl.fabricFehler = "Der Fabric-Metadienst ist nicht erreichbar: Zeitüberschreitung"
		}},
		{name: "wahl-nicht-mehr-da", z: z(fensterapi.ClientWahl{Launcher: "standard", ProfilID: "geloescht", ProfilName: "Altes Profil",
			Pruefung: fensterapi.ClientPruefungFehlt, Hinweis: "Das gewählte Profil „Altes Profil“ gibt es nicht mehr. Wähle ein anderes."}), d: mitErk(alle)},
		{name: "wahl-inkompatibel", z: z(fensterapi.ClientWahl{Launcher: "standard", ProfilID: "redstone", ProfilName: "Redstone-Test",
			Pruefung: fensterapi.ClientPruefungInkompatibel, Hinweis: "Das gewählte Profil „Redstone-Test“ ist nicht mehr kompatibel: Minecraft 1.21.4 statt 26.2."}), d: mitErk(alle)},
		{name: "wahl-launcher-weg", z: z(fensterapi.ClientWahl{Launcher: "laby", ProfilID: "x", ProfilName: "X", Pruefung: fensterapi.ClientPruefungFehlt,
			Hinweis: "Laby Client ist auf diesem PC nicht mehr zu finden. Wähle einen anderen Launcher."}), d: mitErk(nurModrinth)},
		{name: "wahl-laedt", z: z(fensterapi.ClientWahl{Launcher: "standard", ProfilID: "wanderwelt", ProfilName: "wanderwelt", Pruefung: fensterapi.ClientPruefungOffen}),
			d: clientDaten{laeuft: true}},
		{name: "wahl-liest-neu", z: z(gut), d: clientDaten{e: alle, ab: jetzt, laeuft: true}},
		{name: "wahl-fehler", z: z(fensterapi.ClientWahl{}), d: clientDaten{err: "Die laufende wanderwelt antwortet nicht rechtzeitig – bitte gleich noch einmal versuchen.", ab: jetzt}},
		{name: "wahl-fehler-alter-stand", z: z(gut), d: clientDaten{e: alle, err: "Steuerung antwortet nicht", ab: jetzt}},
		{name: "wahl-aktionsfehler", z: z(gut), d: mitErk(alle), vorher: func(u *oberflaeche, _ time.Time) {
			u.client.wahl.fehler = "Dieses Profil gibt es nicht (mehr). Lies die Liste mit „Neu erkennen“ neu ein."
			u.client.wahl.ordnerFehler = "Der Ordner C:\\Users\\Lukas\\AppData\\Roaming\\.minecraft\\mods entsteht erst, wenn das Profil einmal gestartet wurde."
		}},
		{name: "wahl-keine-profile", z: z(fensterapi.ClientWahl{Launcher: "laby"}), d: mitErk(beispielClientErkennung(nil, nil,
			&fensterapi.ClientLauncher{Gefunden: true, Hinweis: "instances.json: nicht lesbar"}))},
	}
}

// ---- reine Funktionen ----

func TestKuerzePfad(t *testing.T) {
	kurz := `C:\Users\Lukas\.minecraft\mods`
	if got := kuerzePfad(kurz, 64); got != kurz {
		t.Errorf("kurzer Pfad verändert: %q", got)
	}
	lang := `C:\Users\Lukas\AppData\Roaming\ModrinthApp\profiles\Wanderwelt Fabric 26.2\mods`
	for _, n := range []int{20, 30, 40, 50, 64} {
		got := kuerzePfad(lang, n)
		if utf8.RuneCountInString(got) > n {
			t.Errorf("n=%d: %q hat %d Zeichen", n, got, utf8.RuneCountInString(got))
		}
		if !strings.HasPrefix(got, `C:\`) || !strings.Contains(got, "…") || !strings.HasSuffix(got, `\mods`) {
			t.Errorf("n=%d: %q", n, got)
		}
		if i := strings.Index(got, "…"); got[i+len("…")] != '\\' {
			t.Errorf("n=%d: nicht an einer Ordnergrenze geschnitten: %q", n, got)
		}
	}
	// Ein einziger langer Name ohne Trenner: mitten im Namen.
	if got := kuerzePfad(`C:\`+strings.Repeat("x", 100), 30); utf8.RuneCountInString(got) > 30 || !strings.Contains(got, "…") {
		t.Errorf("langer Name: %q", got)
	}
	// Umlaute zerreißt es nicht.
	if got := kuerzePfad(`C:\Benutzer\Müller\Änderungen\Überlänge\Größe\mods`+strings.Repeat("ä", 40), 30); !utf8.ValidString(got) {
		t.Errorf("ungültiges UTF-8: %q", got)
	}
}

func TestProfilMeta(t *testing.T) {
	cases := []struct {
		p    fensterapi.ClientProfil
		want string
	}{
		{fensterapi.ClientProfil{MCVersion: "26.2", Loader: "fabric", Geteilt: true}, "Minecraft 26.2 · Fabric · geteilt"},
		{fensterapi.ClientProfil{MCVersion: "1.21.4", Loader: "neoforge"}, "Minecraft 1.21.4 · NeoForge · eigenes Spielverzeichnis"},
		{fensterapi.ClientProfil{Loader: ""}, "Minecraft-Version unbekannt · Loader unbekannt · eigenes Spielverzeichnis"},
		{fensterapi.ClientProfil{MCVersion: "26.2", Loader: "exotisch", Geteilt: true}, "Minecraft 26.2 · Exotisch · geteilt"},
	}
	for _, c := range cases {
		if got := profilMeta(c.p); got != c.want {
			t.Errorf("%q, erwartet %q", got, c.want)
		}
	}
}

// ---- Abfrage der Erkennung (Datenschicht) ----

type clientQuelleAttrappe struct {
	aktionsQuelle
	mu      sync.Mutex
	aufrufe []bool // neu-Wunsch je Aufruf
	e       *fensterapi.ClientErkennung
	err     error
	// antwort: Antwort auf AktionAntwort (JSON), sonst {}.
	antwort map[string]string
}

func (q *clientQuelleAttrappe) ClientProfile(_ context.Context, neu bool) (*fensterapi.ClientErkennung, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.aufrufe = append(q.aufrufe, neu)
	return q.e, q.err
}

func (q *clientQuelleAttrappe) AktionAntwort(ctx context.Context, name string, body, out any) error {
	if err := q.aktionsQuelle.Aktion(ctx, name, body); err != nil {
		return err
	}
	if a := q.antwort[name]; a != "" {
		return json.Unmarshal([]byte(a), out)
	}
	return nil
}

func (q *clientQuelleAttrappe) anzahl() []bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]bool(nil), q.aufrufe...)
}

func warteBis(t *testing.T, was string, f func() bool) {
	t.Helper()
	ende := time.Now().Add(3 * time.Second)
	for !f() {
		if time.Now().After(ende) {
			t.Fatalf("Zeitüberschreitung: %s", was)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Die Erkennung wird nur bei sichtbarem Reiter Client geholt: einmal beim
// Öffnen, nicht im Takt, erneut beim erneuten Öffnen des Reiters und auf „Neu
// erkennen“ (dann mit neu=1). Ein Fehler lässt den letzten guten Stand stehen.
func TestClientErkennungHolen(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	e := beispielClientErkennung(beispielStandardLauncher(), nil, nil)
	q := &clientQuelleAttrappe{e: e}
	d := neueDaten(func() error { return nil }, nil)
	d.c = q
	d.s = schnappschuss{verb: verbunden, runde: 1, z: beispielZustand(jetzt, false, false)}
	ctx := t.Context()

	d.setzeReiter(reiterLog)
	d.runde(ctx)
	if n := len(q.anzahl()); n != 0 {
		t.Fatalf("auf einem anderen Reiter geholt: %d", n)
	}
	d.setzeReiter(reiterClient)
	d.runde(ctx)
	warteBis(t, "erste Erkennung", func() bool { return d.lesen().client.e != nil })
	if got := q.anzahl(); len(got) != 1 || got[0] {
		t.Fatalf("beim Öffnen: %v, erwartet ein Aufruf ohne neu", got)
	}
	// Keine Abfrage im Takt.
	for range 3 {
		d.runde(ctx)
	}
	time.Sleep(20 * time.Millisecond)
	if n := len(q.anzahl()); n != 1 {
		t.Fatalf("im Takt geholt: %d Aufrufe", n)
	}
	// „Neu erkennen“.
	d.clientNeuLaden()
	d.runde(ctx)
	warteBis(t, "neu erkennen", func() bool { return len(q.anzahl()) == 2 })
	if got := q.anzahl(); !got[1] {
		t.Errorf("Neu erkennen ohne neu=1: %v", got)
	}
	// Reiter verlassen und wieder öffnen: wieder prüfen.
	warteBis(t, "fertig", func() bool { return !d.lesen().client.laeuft })
	d.setzeReiter(reiterLog)
	d.setzeReiter(reiterClient)
	d.runde(ctx)
	warteBis(t, "erneutes Öffnen", func() bool { return len(q.anzahl()) == 3 })
	// Fehler: der letzte gute Stand bleibt, der Fehler steht daneben.
	warteBis(t, "fertig", func() bool { return !d.lesen().client.laeuft })
	q.mu.Lock()
	q.e, q.err = nil, errors.New("Steuerung antwortet nicht")
	q.mu.Unlock()
	d.clientNeuLaden()
	d.runde(ctx)
	warteBis(t, "Fehler", func() bool { return d.lesen().client.err != "" })
	if s := d.lesen(); s.client.e == nil || s.client.laeuft {
		t.Errorf("nach Fehler: %+v", s.client)
	}
	// Erfolg löscht den Fehler.
	q.mu.Lock()
	q.e, q.err = e, nil
	q.mu.Unlock()
	d.clientNeuLaden()
	d.runde(ctx)
	warteBis(t, "Erfolg", func() bool { return d.lesen().client.err == "" && len(q.anzahl()) == 5 })
}

// Eine Quelle ohne ClientProfile (ältere Instanz oder Test) lässt den Reiter
// leben: nichts wird geholt, der Reiter zeigt „wird gelesen“.
func TestClientErkennungAlteQuelle(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	d := neueDaten(func() error { return nil }, nil)
	d.c = &aktionsQuelle{}
	d.s = schnappschuss{verb: verbunden, runde: 1, z: beispielZustand(jetzt, false, false)}
	d.setzeReiter(reiterClient)
	d.runde(t.Context())
	if s := d.lesen(); s.client.laeuft || s.client.e != nil {
		t.Fatalf("%+v", s.client)
	}
}

// ---- Bedienung ----

func neuerWahlTest(t *testing.T, w fensterapi.ClientWahl, e *fensterapi.ClientErkennung) (*bedienTest, *clientQuelleAttrappe) {
	t.Helper()
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	z := beispielZustand(jetzt, false, false)
	z.ClientWahl = w
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z, client: clientDaten{e: e, ab: jetzt}}, reiterClient)
	q := &clientQuelleAttrappe{antwort: map[string]string{}}
	b.q = &q.aktionsQuelle
	b.u.d.c = q
	return b, q
}

func (b *bedienTest) wahlAktionen(q *clientQuelleAttrappe) []string {
	var out []string
	for _, a := range q.liste() {
		if !strings.HasPrefix(a, "clientwahl") {
			continue
		}
		out = append(out, a)
	}
	return out
}

// Ein Klick auf eine gefundene Kachel schickt die Wahl und zeigt sie sofort;
// sind mehrere Profile kompatibel, wählt der Nutzer danach selbst, gibt es
// genau eins, wird es gleich genommen. Nicht gefundene Kacheln tun nichts.
func TestClientKachelKlick(t *testing.T) {
	e := beispielClientErkennung(beispielStandardLauncher(), beispielModrinthLauncher(), nil)
	b, q := neuerWahlTest(t, fensterapi.ClientWahl{}, e)
	b.bild()
	w := &b.u.client.wahl

	w.kacheln[1].Click() // Modrinth: zwei kompatible Profile
	b.bild()
	if got := b.warte(1); len(got) != 1 || got[0] != `clientwahl {"launcher":"modrinth","profil":""}` {
		t.Fatalf("Aktionen %q", got)
	}
	b.bild()
	if l, p := w.gewaehlt(b.u.d.s.z, b.jetzt, 1); l != "modrinth" || p != "" {
		t.Fatalf("gezeigte Wahl %q %q", l, p)
	}

	// Standard hat genau ein kompatibles Profil: gleich gewählt.
	w.kacheln[0].Click()
	b.bild()
	if got := b.warte(2); len(got) != 2 || got[1] != `clientwahl {"launcher":"standard","profil":"wanderwelt"}` {
		t.Fatalf("Aktionen %q", got)
	}

	// Laby ist nicht gefunden: nichts.
	n := len(q.liste())
	w.kacheln[2].Click()
	b.bild()
	if got := b.warte(n); len(got) != n {
		t.Fatalf("nicht gefundener Launcher schickt: %q", got)
	}
}

// Ein Klick auf einen schon gewählten Launcher oder ein schon gewähltes
// Profil schickt nichts; ein nicht kompatibles Profil ist nicht wählbar.
func TestClientProfilKlick(t *testing.T) {
	e := beispielClientErkennung(beispielStandardLauncher(), beispielModrinthLauncher(), nil)
	gut := fensterapi.ClientWahl{Launcher: "modrinth", ProfilID: "wanderwelt-fabric", ProfilName: "Wanderwelt Fabric 26.2",
		ModsOrdner: `C:\m\mods`, Pruefung: fensterapi.ClientPruefungOK}
	b, q := neuerWahlTest(t, gut, e)
	b.bild()
	w := &b.u.client.wahl

	w.kacheln[1].Click() // schon gewählt
	w.zeile("modrinth\x00wanderwelt-fabric").Click()
	w.zeile("modrinth\x00vanilla").Click() // nicht kompatibel
	b.bild()
	time.Sleep(30 * time.Millisecond)
	if got := b.wahlAktionen(q); len(got) != 0 {
		t.Fatalf("schickt: %q", got)
	}

	w.zeile("modrinth\x00lang").Click()
	b.bild()
	if got := b.warte(1); len(got) != 1 || got[0] != `clientwahl {"launcher":"modrinth","profil":"lang"}` {
		t.Fatalf("Aktionen %q", got)
	}
	b.bild()
	if l, p := w.gewaehlt(b.u.d.s.z, b.jetzt, 1); l != "modrinth" || p != "lang" {
		t.Fatalf("gezeigte Wahl %q %q", l, p)
	}
}

// Scheitert die Wahl, steht der Fehler da und die Anzeige kehrt zur Wahl des
// Zustands zurück.
func TestClientWahlFehler(t *testing.T) {
	e := beispielClientErkennung(beispielStandardLauncher(), beispielModrinthLauncher(), nil)
	b, q := neuerWahlTest(t, fensterapi.ClientWahl{Launcher: "standard"}, e)
	b.u.d.c = &fehlerQuelle{clientQuelleAttrappe: q, fehler: "Dieses Profil gibt es nicht (mehr)."}
	b.bild()
	w := &b.u.client.wahl
	w.zeile("standard\x00wanderwelt").Click()
	b.bild()
	warteBis(t, "Fehler", func() bool { b.u.d.abarbeiten(); return w.fehler != "" })
	if !strings.Contains(w.fehler, "gibt es nicht (mehr)") {
		t.Errorf("Fehler %q", w.fehler)
	}
	b.bild()
	if l, p := w.gewaehlt(b.u.d.s.z, b.jetzt, 1); l != "standard" || p != "" {
		t.Errorf("Anzeige nach Fehler %q %q", l, p)
	}
	if !b.u.d.lesen().client.neu {
		t.Error("nach dem Fehler nicht neu gelesen")
	}
}

type fehlerQuelle struct {
	*clientQuelleAttrappe
	fehler string
}

func (f *fehlerQuelle) Aktion(ctx context.Context, name string, body any) error {
	f.clientQuelleAttrappe.aktionsQuelle.Aktion(ctx, name, body)
	return errors.New(f.fehler)
}

// „Ordner öffnen“ ist nur bei gewähltem, geprüftem Profil bedienbar und
// schickt dann die Aktion ohne Pfad.
func TestClientOrdnerOeffnen(t *testing.T) {
	e := beispielClientErkennung(beispielStandardLauncher(), nil, nil)
	gut := fensterapi.ClientWahl{Launcher: "standard", ProfilID: "wanderwelt", ProfilName: "wanderwelt", Pruefung: fensterapi.ClientPruefungOK}
	b, q := neuerWahlTest(t, gut, e)
	b.bild()
	w := &b.u.client.wahl
	w.ordner.Click()
	b.bild()
	if got := b.warte(1); len(got) != 1 || got[0] != "clientordner null" {
		t.Fatalf("Aktionen %q", got)
	}
	_ = q

	// Nicht mehr kompatibel (Prüfung): gesperrt.
	schlecht := gut
	schlecht.Pruefung = fensterapi.ClientPruefungInkompatibel
	b2, q2 := neuerWahlTest(t, schlecht, e)
	b2.bild()
	b2.u.client.wahl.ordner.Click()
	b2.bild()
	time.Sleep(30 * time.Millisecond)
	if got := q2.liste(); len(got) != 0 {
		t.Fatalf("gesperrter Knopf schickt: %q", got)
	}
	// Kein Profil gewählt: gesperrt.
	b3, q3 := neuerWahlTest(t, fensterapi.ClientWahl{Launcher: "standard"}, e)
	b3.bild()
	b3.u.client.wahl.ordner.Click()
	b3.bild()
	time.Sleep(30 * time.Millisecond)
	if got := q3.liste(); len(got) != 0 {
		t.Fatalf("ohne Profil schickt: %q", got)
	}
}

// „Neu erkennen“ verlangt eine frische Erkennung und räumt Fehlermeldungen
// auf; während des Lesens ist der Knopf gesperrt.
func TestClientNeuErkennen(t *testing.T) {
	e := beispielClientErkennung(beispielStandardLauncher(), nil, nil)
	b, _ := neuerWahlTest(t, fensterapi.ClientWahl{}, e)
	b.u.client.wahl.fehler, b.u.client.wahl.ordnerFehler = "alt", "alt"
	b.bild()
	b.u.client.wahl.neu.Click()
	b.bild()
	if !b.u.d.lesen().client.neu || b.u.client.wahl.fehler != "" || b.u.client.wahl.ordnerFehler != "" {
		t.Fatalf("neu=%v fehler=%q", b.u.d.lesen().client.neu, b.u.client.wahl.fehler)
	}
	// Läuft schon: kein weiterer Wunsch.
	b.u.d.mu.Lock()
	b.u.d.s.client.neu, b.u.d.s.client.laeuft = false, true
	b.u.d.mu.Unlock()
	b.u.client.wahl.neu.Click()
	b.bild()
	if b.u.d.lesen().client.neu {
		t.Error("Wunsch trotz laufender Erkennung")
	}
}

// Fabric: Die Karte erscheint nur im Standard-Launcher bei fehlendem Fabric;
// der Klick öffnet eine Rückfrage (Text nennt Ziel und Ordner), erst „Installieren“
// schickt die Aktion; Abbrechen und Escape schicken nichts; danach steht das
// Ergebnis da und die Erkennung wird neu gelesen.
func TestFabricInstallieren(t *testing.T) {
	fehlt := beispielStandardLauncher()
	fehlt.FabricFehlt = true
	e := beispielClientErkennung(fehlt, beispielModrinthLauncher(), nil)
	b, q := neuerWahlTest(t, fensterapi.ClientWahl{Launcher: "standard"}, e)
	q.antwort["fabricinstall"] = `{"ID":"fabric-loader-0.20.1-26.2","Neu":true,"Hinweis":""}`
	b.bild()
	w := &b.u.client.wahl

	w.fabric.Click()
	b.bild()
	if b.u.rf == nil || !strings.Contains(b.u.rf.titel, "Fabric für Minecraft 26.2") ||
		!strings.Contains(b.u.rf.text, `.minecraft\versions\fabric-loader-<Version>-26.2`) || !strings.Contains(b.u.rf.text, "nichts Vorhandenes") {
		t.Fatalf("Rückfrage %+v", b.u.rf)
	}
	if got := q.liste(); len(got) != 0 {
		t.Fatalf("vor der Antwort geschickt: %q", got)
	}
	// Escape: nichts.
	b.r.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	b.bild()
	if b.u.rf != nil || len(q.liste()) != 0 {
		t.Fatalf("Escape: rf=%v Aktionen %q", b.u.rf, q.liste())
	}
	// Abbrechen.
	w.fabric.Click()
	b.bild()
	b.u.rfNo.Click()
	b.bild()
	if b.u.rf != nil || len(q.liste()) != 0 {
		t.Fatalf("Abbrechen: rf=%v Aktionen %q", b.u.rf, q.liste())
	}
	// Installieren.
	w.fabric.Click()
	b.bild()
	b.u.rfJa.Click()
	b.bild()
	if got := b.warte(1); len(got) != 1 || got[0] != "fabricinstall null" {
		t.Fatalf("Aktionen %q", got)
	}
	warteBis(t, "Ergebnis", func() bool { b.u.d.abarbeiten(); return w.fabricErfolg != "" })
	if !strings.Contains(w.fabricErfolg, "fabric-loader-0.20.1-26.2") || w.fabricWartet || w.fabricFehler != "" {
		t.Errorf("Erfolg %q wartet=%v fehler=%q", w.fabricErfolg, w.fabricWartet, w.fabricFehler)
	}
	if !b.u.d.lesen().client.neu {
		t.Error("danach nicht neu erkannt")
	}
}

func TestFabricInstallierenFehler(t *testing.T) {
	fehlt := beispielStandardLauncher()
	fehlt.FabricFehlt = true
	e := beispielClientErkennung(fehlt, nil, nil)
	b, q := neuerWahlTest(t, fensterapi.ClientWahl{}, e)
	b.u.d.c = &fehlerQuelle{clientQuelleAttrappe: q, fehler: "Der Fabric-Metadienst ist nicht erreichbar: Zeitüberschreitung"}
	b.bild()
	w := &b.u.client.wahl
	w.fabric.Click()
	b.bild()
	b.u.rfJa.Click()
	b.bild()
	warteBis(t, "Fehler", func() bool { b.u.d.abarbeiten(); return w.fabricFehler != "" })
	if !strings.Contains(w.fabricFehler, "Metadienst ist nicht erreichbar") || w.fabricWartet || w.fabricErfolg != "" {
		t.Errorf("Fehler %q wartet=%v", w.fabricFehler, w.fabricWartet)
	}
}

// Die Fabric-Karte gibt es nur, wenn Fabric im Standard-Launcher fehlt und
// kein anderer Launcher gewählt ist.
func TestFabricKarteSichtbarkeit(t *testing.T) {
	fehlt := beispielStandardLauncher()
	fehlt.FabricFehlt = true
	ok := beispielStandardLauncher()
	cases := []struct {
		name string
		w    fensterapi.ClientWahl
		e    *fensterapi.ClientErkennung
		want bool
	}{
		{"fehlt, nichts gewählt", fensterapi.ClientWahl{}, beispielClientErkennung(fehlt, beispielModrinthLauncher(), nil), true},
		{"fehlt, Standard gewählt", fensterapi.ClientWahl{Launcher: "standard"}, beispielClientErkennung(fehlt, nil, nil), true},
		{"fehlt, Modrinth gewählt", fensterapi.ClientWahl{Launcher: "modrinth"}, beispielClientErkennung(fehlt, beispielModrinthLauncher(), nil), false},
		{"da", fensterapi.ClientWahl{Launcher: "standard"}, beispielClientErkennung(ok, nil, nil), false},
		{"Standard nicht gefunden", fensterapi.ClientWahl{}, beispielClientErkennung(nil, beispielModrinthLauncher(), nil), false},
		{"noch nicht gelesen", fensterapi.ClientWahl{}, nil, false},
	}
	for _, c := range cases {
		b, _ := neuerWahlTest(t, c.w, c.e)
		b.bild()
		// Der Knopf wird nur gezeichnet, wenn die Karte da ist: Fokus per Tab erreichbar.
		erreicht := false
		for range 60 {
			b.r.MoveFocus(key.FocusForward)
			b.bild()
			if b.r.Source().Focused(&b.u.client.wahl.fabric) {
				erreicht = true
				break
			}
		}
		if erreicht != c.want {
			t.Errorf("%s: Karte sichtbar=%v, erwartet %v", c.name, erreicht, c.want)
		}
	}
}

// Tastatur: Verfügbare Kacheln und kompatible Profile sind per Tab
// erreichbar, nicht gefundene Launcher und nicht kompatible Profile nicht.
func TestClientTabFolge(t *testing.T) {
	e := beispielClientErkennung(beispielStandardLauncher(), nil, beispielLabyLauncher())
	gut := fensterapi.ClientWahl{Launcher: "standard", ProfilID: "wanderwelt", ProfilName: "wanderwelt", Pruefung: fensterapi.ClientPruefungOK}
	b, _ := neuerWahlTest(t, gut, e)
	b.bild()
	w := &b.u.client.wahl
	tags := map[string]any{
		"Neu erkennen":        &w.neu,
		"Kachel Standard":     &w.kacheln[0],
		"Kachel Modrinth":     &w.kacheln[1],
		"Kachel Laby":         &w.kacheln[2],
		"Profil wanderwelt":   w.zeile("standard\x00wanderwelt"),
		"Profil Vanilla":      w.zeile("standard\x00latest-release"),
		"Profil Redstone":     w.zeile("standard\x00redstone"),
		"Ordner öffnen":       &w.ordner,
		"Fabric installieren": &w.fabric,
	}
	var reihe []string
	gesehen := map[string]bool{}
	for range 40 {
		b.r.MoveFocus(key.FocusForward)
		b.bild()
		for name, tag := range tags {
			if b.r.Source().Focused(tag) && !gesehen[name] {
				gesehen[name] = true
				reihe = append(reihe, name)
			}
		}
	}
	want := []string{"Neu erkennen", "Kachel Standard", "Kachel Laby", "Profil wanderwelt", "Ordner öffnen"}
	if strings.Join(reihe, ",") != strings.Join(want, ",") {
		t.Fatalf("Tab-Folge %v, erwartet %v", reihe, want)
	}
}

// Beim Wählen eines Launchers im Zustand bleibt die Anzeige bei der
// angeklickten Wahl, bis der Zustand sie zeigt; zeigt er sie, ist der Merker weg.
func TestClientWahlMerker(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	z := beispielZustand(jetzt, false, false)
	var w wahlAnsicht
	w.gemerkt.setze([2]string{"laby", ""}, jetzt, 1)
	if l, p := w.gewaehlt(z, jetzt.Add(time.Second), 1); l != "laby" || p != "" {
		t.Fatalf("gemerkt: %q %q", l, p)
	}
	z.ClientWahl = fensterapi.ClientWahl{Launcher: "laby"}
	if l, _ := w.gewaehlt(z, jetzt.Add(2*time.Second), 1); l != "laby" || w.gemerkt.aktiv {
		t.Fatal("Merker nach Angleichen noch aktiv")
	}
	// Eine neue Instanz (andere Runde) vergisst den Merker.
	w.gemerkt.setze([2]string{"standard", "x"}, jetzt, 1)
	if l, _ := w.gewaehlt(z, jetzt, 2); l != "laby" {
		t.Fatalf("Runde: %q", l)
	}
}

func (f *fehlerQuelle) AktionAntwort(ctx context.Context, name string, body, out any) error {
	return f.Aktion(ctx, name, body)
}
