package fenster

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Tests der Mod-Bibliothek (Einstellungen › Client). Nichts hier schreibt
// Dateien oder spricht mit dem Netz: Die Instanz ist eine Attrappe im Speicher.

// ---- Beispieldaten ----

func beispielModsEintraege() []fensterapi.ClientModEintrag {
	return []fensterapi.ClientModEintrag{
		{ID: "fabric-api", Name: "Fabric API", Kategorie: fensterapi.ClientModKern, Version: "0.161.0+26.2", Groesse: 2566123,
			Beschreibung: "Grundbaustein, den fast alle Fabric-Mods brauchen.", Voreinstellung: true, Haken: true, Waehlbar: true, BedingungErfuellt: true,
			Status: fensterapi.ClientModEigen, StatusText: "Installiert (an), Version 0.161.0+26.2", An: true, InstalliertVersion: "0.161.0+26.2",
			Datei: "fabric-api-0.161.0+26.2.jar"},
		{ID: "sodium", Name: "Sodium", Kategorie: fensterapi.ClientModKern, Version: "0.9.2", Groesse: 1885572, AbhaengigVon: []string{"fabric-api"},
			Beschreibung: "Beschleunigt die Darstellung deutlich: weniger Ruckler, mehr Bilder pro Sekunde. Kern der Fernsicht.", Voreinstellung: true, Haken: true,
			Waehlbar: true, BedingungErfuellt: true, Status: fensterapi.ClientModUpdate, Update: true, An: true, InstalliertVersion: "0.9.1",
			StatusText: "Update verfügbar: installiert 0.9.1, neu 0.9.2", Datei: "sodium-fabric-0.9.1+mc26.2.jar"},
		{ID: "distanthorizons", Name: "Distant Horizons", Kategorie: fensterapi.ClientModKern, Version: "3.3.3-26.2", Groesse: 27766022, AbhaengigVon: []string{"fabric-api"},
			Beschreibung: "Zeigt weit entfernte Landschaft als vereinfachte Fernsicht, weit über die Sichtweite des Spiels hinaus.", Voreinstellung: true, Haken: true,
			Waehlbar: true, BedingungErfuellt: true, Status: fensterapi.ClientModMitgenutzt, An: true, InstalliertVersion: "3.3.3-26.2",
			StatusText: "Bereits vorhanden (mitgenutzt), Version 3.3.3-26.2", Datei: "DistantHorizons-3.3.3-26.2.jar"},
		{ID: "nvidium", Name: "Nvidium", Kategorie: fensterapi.ClientModRender, Version: "0.4.4-beta6-26.2", Groesse: 166469, AbhaengigVon: []string{"sodium"},
			Beschreibung: "Zeichnet die Welt mit den Mesh-Shadern von NVIDIA-Karten noch schneller. Baut auf Sodium auf.", Bedingung: "nvidia", BedingungErfuellt: true,
			Voreinstellung: true, Haken: true, Waehlbar: true, Status: fensterapi.ClientModNichtInstalliert, StatusText: "Nicht installiert",
			Hinweis: "Mit aktiven Shadern arbeitet Nvidium nicht, Sodium übernimmt automatisch. Auf Notebooks mit Intel- und NVIDIA-Karte läuft Minecraft oft auf der Intel-Karte; dann bringt Nvidium nichts."},
		{ID: "iris", Name: "Iris Shaders", Kategorie: fensterapi.ClientModShader, Version: "1.11.4+26.2", Groesse: 2821616, AbhaengigVon: []string{"sodium"},
			Beschreibung: "Optional: Shader-Pakete für eine andere Optik (Schatten, Wasser, Himmel). Baut auf Sodium auf.", BedingungErfuellt: true, Waehlbar: true,
			Status: fensterapi.ClientModAndereVersion, StatusText: "Andere Version vorhanden (v1.7.0)", InstalliertVersion: "1.7.0", An: true,
			Datei: "iris-1.7.0.jar", Warnung: "Version 1.7.0 ist zu alt für Minecraft 26.2."},
		{ID: "lodsync", Name: "Wanderwelt Fernsicht (lodsync)", Kategorie: fensterapi.ClientModWanderwelt, Version: "", BedingungErfuellt: true,
			Beschreibung: "Füllt Distant Horizons mit dem neuesten Stand der Welt vom Server.", Voreinstellung: true,
			Status: fensterapi.ClientModNichtVerfuegbar, StatusText: "Für Minecraft 26.2 noch nicht verfügbar."},
	}
}

func beispielModsAnsicht(jetzt time.Time) *fensterapi.ClientMods {
	return &fensterapi.ClientMods{
		Verfuegbar: true, Gelesen: true, Ordner: `C:\Users\Lukas\AppData\Roaming\.minecraft\mods`, Launcher: fensterapi.LauncherStandard,
		ProfilName: "wanderwelt", Zielversion: "26.2", Katalog: "koordinator",
		GPU:       fensterapi.ClientGPU{NVIDIA: true, Karten: []string{"NVIDIA GeForce RTX 4070 Laptop GPU", "Intel(R) Iris(R) Xe Graphics"}, Hinweis: "NVIDIA-Karte mit Mesh-Shadern erkannt. Auf Notebooks mit Intel- und NVIDIA-Karte läuft Minecraft oft auf der Intel-Karte: Nvidium bleibt abschaltbar."},
		Eintraege: beispielModsEintraege(), Stand: jetzt,
	}
}

// beispielModsLive: der Teil, den der Zustand trägt.
func beispielModsLive(m *fensterapi.ClientMods) fensterapi.ClientMods {
	return fensterapi.ClientMods{Verfuegbar: m.Verfuegbar, Hinweis: m.Hinweis, Gelesen: m.Gelesen, Ordner: m.Ordner}
}

type beispielMods struct {
	name   string
	z      *fensterapi.Zustand
	d      modsDaten
	vorher func(u *oberflaeche, jetzt time.Time)
}

func beispielModsAnsichten(jetzt time.Time) []beispielMods {
	gut := fensterapi.ClientWahl{Launcher: "standard", ProfilID: "wanderwelt", ProfilName: "wanderwelt",
		ModsOrdner: `C:\Users\Lukas\AppData\Roaming\.minecraft\mods`, Pruefung: fensterapi.ClientPruefungOK}
	var out []beispielMods
	add := func(name string, m *fensterapi.ClientMods, mut func(z *fensterapi.Zustand, m *fensterapi.ClientMods), d func(*modsDaten), vorher func(*oberflaeche, time.Time)) {
		z := beispielZustand(jetzt, false, false)
		z.ClientWahl = gut
		if m != nil {
			z.ClientMods = beispielModsLive(m)
		}
		if mut != nil {
			mut(z, m)
		}
		md := modsDaten{m: m, ab: jetzt, nr: 1}
		if d != nil {
			d(&md)
		}
		out = append(out, beispielMods{name: "mods-" + name, z: z, d: md, vorher: vorher})
	}
	scroll := func(px int) func(*oberflaeche, time.Time) {
		return func(u *oberflaeche, _ time.Time) {
			u.modsS.liste.Position.First, u.modsS.liste.Position.Offset = 0, px
		}
	}

	add("voll", beispielModsAnsicht(jetzt), nil, nil, scroll(0))
	// Alles übernommen: die feste Leiste unten rechts fehlt.
	uebernommen := beispielModsAnsicht(jetzt)
	allesInBetrieb(uebernommen)
	add("uebernommen", uebernommen, nil, nil, scroll(0))
	add("voll-unten", beispielModsAnsicht(jetzt), nil, nil, func(u *oberflaeche, _ time.Time) {
		u.modsS.liste.Position.First, u.modsS.liste.Position.Offset = 1, 0
	})
	// Die Fernsicht steht eingerückt unter Distant Horizons.
	add("kern-fernsicht", func() *fensterapi.ClientMods {
		m := beispielModsAnsicht(jetzt)
		eintragMit(m, "lodsync", func(e *fensterapi.ClientModEintrag) {
			e.Waehlbar, e.Version, e.Groesse, e.Haken = true, "0.2.0", 113911, true
			e.Status, e.StatusText = fensterapi.ClientModNichtInstalliert, "Nicht installiert"
			e.AbhaengigVon = []string{"fabric-api", "distanthorizons"}
		})
		return m
	}(), nil, nil, func(u *oberflaeche, _ time.Time) {
		u.modsS.liste.Position.First, u.modsS.liste.Position.Offset = 2, 330
	})
	add("haken-geaendert", beispielModsAnsicht(jetzt), nil, nil, func(u *oberflaeche, _ time.Time) {
		u.modsS.mods.nr = 1
		u.modsS.mods.schalterFuer("iris").Value = true
		u.modsS.mods.schalterFuer("fabric-api").Value = false
		u.modsS.liste.Position.First = 0
	})
	add("ohne-profil", func() *fensterapi.ClientMods {
		m := beispielModsAnsicht(jetzt)
		m.Verfuegbar, m.Gelesen, m.Ordner, m.ProfilName, m.Launcher = false, false, "", "", ""
		m.Hinweis = "Wähle zuerst einen Launcher und ein Profil (Einstellungen › Client)."
		for i := range m.Eintraege {
			m.Eintraege[i].Status, m.Eintraege[i].StatusText, m.Eintraege[i].Datei, m.Eintraege[i].Warnung = fensterapi.ClientModNichtInstalliert, "", "", ""
		}
		return m
	}(), func(z *fensterapi.Zustand, _ *fensterapi.ClientMods) {
		z.ClientWahl = fensterapi.ClientWahl{}
		z.ClientMods = fensterapi.ClientMods{Hinweis: "Wähle zuerst einen Launcher und ein Profil (Einstellungen › Client)."}
	}, nil, scroll(0))
	add("laedt", nil, nil, func(d *modsDaten) { d.laeuft, d.nr = true, 0 }, scroll(0))
	add("fehler", nil, nil, func(d *modsDaten) {
		d.err = "die laufende wanderwelt-Version kennt das noch nicht – bitte wanderwelt neu starten"
	}, scroll(0))
	add("fehler-alter-stand", beispielModsAnsicht(jetzt), nil, func(d *modsDaten) { d.err = "Steuerung antwortet nicht" }, scroll(0))
	add("leer", func() *fensterapi.ClientMods {
		m := beispielModsAnsicht(jetzt)
		m.Eintraege, m.Katalog, m.KatalogHinweis = nil, "eingebaut", "Der Koordinator ist nicht erreichbar: eingebauter Katalog."
		return m
	}(), nil, nil, scroll(0))
	add("ein-eintrag", func() *fensterapi.ClientMods {
		m := beispielModsAnsicht(jetzt)
		m.Eintraege = m.Eintraege[3:4]
		m.GPU = fensterapi.ClientGPU{Unbekannt: true, Hinweis: "Die Grafikkarte ließ sich nicht erkennen. Nvidium kannst du selbst wählen, wenn du eine NVIDIA-Karte ab GTX 16xx/RTX 20xx hast."}
		m.Eintraege[0].BedingungText = "Die Grafikkarte wurde nicht erkannt; du entscheidest, ob du eine NVIDIA-Karte ab GTX 16xx/RTX 20xx hast."
		m.Eintraege[0].Haken = false
		return m
	}(), nil, nil, scroll(0))
	add("keine-nvidia", func() *fensterapi.ClientMods {
		m := beispielModsAnsicht(jetzt)
		m.GPU = fensterapi.ClientGPU{Karten: []string{"Intel(R) UHD Graphics 770"}, Hinweis: "Keine NVIDIA-Karte mit Mesh-Shadern erkannt: Nvidium ist nicht wählbar."}
		n := &m.Eintraege[3]
		n.Waehlbar, n.BedingungErfuellt, n.Haken = false, false, false
		n.BedingungText = "Keine NVIDIA-Karte mit Mesh-Shadern erkannt (GTX 16xx, RTX 20xx und neuer)."
		return m
	}(), nil, nil, scroll(0))
	add("viele", func() *fensterapi.ClientMods {
		m := beispielModsAnsicht(jetzt)
		for i := range 18 {
			m.Eintraege = append(m.Eintraege, fensterapi.ClientModEintrag{ID: fmt.Sprintf("extra-%d", i), Name: fmt.Sprintf("Eine Mod mit einem sehr langen Namen, der umbrechen muss, Nummer %d", i),
				Kategorie: []string{"kern", "render", "shader", "wanderwelt", "unbekannt"}[i%5], Version: "1.0." + fmt.Sprint(i), Groesse: int64(i+1) << 20,
				Beschreibung: "Eine lange Beschreibung, die über mehrere Zeilen laufen darf und trotzdem nicht abgeschnitten werden soll, auch nicht im schmalen Fenster.",
				Waehlbar:     true, BedingungErfuellt: true, Status: fensterapi.ClientModNichtInstalliert, StatusText: "Nicht installiert"})
		}
		return m
	}(), nil, nil, scroll(0))
	add("viele-unten", func() *fensterapi.ClientMods {
		m := beispielModsAnsicht(jetzt)
		for i := range 18 {
			m.Eintraege = append(m.Eintraege, fensterapi.ClientModEintrag{ID: fmt.Sprintf("extra-%d", i), Name: fmt.Sprintf("Mod %d", i), Kategorie: "render", Version: "1.0",
				Waehlbar: true, BedingungErfuellt: true, Status: fensterapi.ClientModNichtInstalliert, StatusText: "Nicht installiert"})
		}
		return m
	}(), nil, nil, func(u *oberflaeche, _ time.Time) {
		u.modsS.liste.Position.First, u.modsS.liste.Position.Offset = 3, 0
	})
	add("veraltet-ordner-fehlt", func() *fensterapi.ClientMods {
		m := beispielModsAnsicht(jetzt)
		m.OrdnerFehlt, m.ListeKaputt = true, true
		m.Hinweise = []string{"Nachgeholt: sodium (ausschalten).", "212 Dateien im Ordner; das Einlesen kann dauern."}
		return m
	}(), func(z *fensterapi.Zustand, _ *fensterapi.ClientMods) { z.ClientMods.Veraltet = true }, nil, scroll(0))
	for _, c := range []struct {
		name   string
		aktion fensterapi.ClientModAktion
	}{
		{"laeuft", fensterapi.ClientModAktion{Laeuft: true, Schritt: 2, Schritte: 5, Text: "Lade Distant Horizons 3.3.3-26.2 …", Bytes: 12 << 20, Gesamt: 27766022, Gestartet: jetzt}},
		{"laeuft-ohne-gesamt", fensterapi.ClientModAktion{Laeuft: true, Schritt: 1, Schritte: 3, Text: "Wird vorbereitet …", Gesamt: -1, Gestartet: jetzt}},
		{"ergebnis", fensterapi.ClientModAktion{Fertig: true, Gestartet: jetzt.Add(-time.Minute), Beendet: jetzt.Add(-20 * time.Second), Ergebnisse: []fensterapi.ClientModErgebnis{
			{ID: "fabric-api", Name: "Fabric API", Art: fensterapi.ClientModInstallieren, Datei: "fabric-api-0.161.0+26.2.jar", Ok: true, Text: "Installiert."},
			{ID: "sodium", Name: "Sodium", Art: fensterapi.ClientModAktualisieren, Ok: false, Gesperrt: true, Text: "Die Datei ist gesperrt (Minecraft läuft): wird beim nächsten Start angewendet."},
			{ID: "iris", Name: "Iris Shaders", Art: fensterapi.ClientModMitnutzen, Ok: true, Uebersprungen: true, Text: "Bereits vorhanden, wird mitgenutzt."},
			{ID: "nvidium", Name: "Nvidium", Art: fensterapi.ClientModInstallieren, Text: "Prüfsumme stimmt nicht: Die Datei wurde verworfen."},
		}, Fehler: "Nicht alle Schritte sind gelungen."}},
		{"ergebnis-leer", fensterapi.ClientModAktion{Fertig: true, Gestartet: jetzt.Add(-time.Minute), Beendet: jetzt.Add(-5 * time.Second)}},
	} {
		add(c.name, beispielModsAnsicht(jetzt), func(z *fensterapi.Zustand, _ *fensterapi.ClientMods) {
			z.ClientMods.Aktion = c.aktion
			if c.name == "ergebnis" {
				z.ClientMods.Fehler = []string{"Nvidium: Prüfsumme stimmt nicht."}
			}
		}, nil, func(u *oberflaeche, _ time.Time) { u.modsS.liste.Position.First = 0 })
	}
	add("ausstehend", beispielModsAnsicht(jetzt), func(z *fensterapi.Zustand, m *fensterapi.ClientMods) {
		z.ClientMods.Ausstehend = []fensterapi.ClientModAusstehend{{ID: "sodium", Name: "Sodium", Art: "ausschalten", Text: "Sodium: ausschalten wird beim nächsten Start angewendet (die Datei ist gesperrt)."}}
	}, nil, scroll(0))
	add("rueckfrage", beispielModsAnsicht(jetzt), nil, nil, func(u *oberflaeche, _ time.Time) {
		p := beispielModsPlan("plan-1")
		u.modsS.mods.planErhalten(u, p, true)
	})
	add("rueckfrage-lang", beispielModsAnsicht(jetzt), nil, nil, func(u *oberflaeche, _ time.Time) {
		p := beispielModsPlan("plan-1")
		var b strings.Builder
		b.WriteString(p.Frage)
		for i := range 30 {
			fmt.Fprintf(&b, "\n- Mod Nummer %d installieren → mod-nummer-%d-1.0.jar (1 MB)", i, i)
		}
		p.Frage = b.String()
		u.modsS.mods.planErhalten(u, p, true)
	})
	add("rueckfrage-loeschen", beispielModsAnsicht(jetzt), nil, nil, func(u *oberflaeche, _ time.Time) {
		p := &fensterapi.ClientModsPlan{PlanID: "plan-2", Ordner: `C:\m\mods`, Aktionen: []fensterapi.ClientModPlanAktion{
			{Art: fensterapi.ClientModEntfernen, ID: "sodium", Name: "Sodium", Von: "sodium-fabric-0.9.1+mc26.2.jar", Text: "Sodium entfernen: sodium-fabric-0.9.1+mc26.2.jar wird gelöscht"}},
			Frage: "wanderwelt ändert im Mods-Ordner C:\\m\\mods:\n- Sodium entfernen: sodium-fabric-0.9.1+mc26.2.jar wird gelöscht\n\nAndere Dateien im Ordner fasst wanderwelt nicht an."}
		u.modsS.mods.planErhalten(u, p, true)
	})
	add("hinweis-leerer-plan", beispielModsAnsicht(jetzt), nil, nil, func(u *oberflaeche, _ time.Time) {
		u.modsS.liste.Position.First = 0
		u.modsS.mods.hinweis, u.modsS.mods.hinweisWarn = "Im Mods-Ordner gibt es nichts zu ändern.\n- Iris Shaders: Andere Version vorhanden (v1.7.0): wanderwelt legt nichts daneben.", true
	})
	add("plan-fehler", beispielModsAnsicht(jetzt), nil, nil, func(u *oberflaeche, _ time.Time) {
		u.modsS.liste.Position.First = 0
		u.modsS.mods.fehler = "Diese Rückfrage gilt nicht (mehr). Bitte neu auswählen."
	})
	return out
}

func beispielModsPlan(id string) *fensterapi.ClientModsPlan {
	return &fensterapi.ClientModsPlan{
		PlanID: id, Ordner: `C:\Users\Lukas\AppData\Roaming\.minecraft\mods`, OrdnerAnlegen: true, Datenmenge: 2821616 + 1885572,
		Aktionen: []fensterapi.ClientModPlanAktion{
			{Art: fensterapi.ClientModInstallieren, ID: "iris", Name: "Iris Shaders", Version: "1.11.4+26.2", Datei: "iris-fabric-1.11.4+mc26.2_wanderwelt.jar", Umbenannt: true, Groesse: 2821616,
				Text: "Iris Shaders 1.11.4+26.2 installieren → iris-fabric-1.11.4+mc26.2_wanderwelt.jar (2,7 MB) – der Dateiname ist schon belegt, deshalb mit Suffix _wanderwelt"},
			{Art: fensterapi.ClientModAktualisieren, ID: "sodium", Name: "Sodium", Version: "0.9.2", Von: "sodium-fabric-0.9.1+mc26.2.jar", Datei: "sodium-fabric-0.9.2+mc26.2.jar", Groesse: 1885572,
				Text: "Sodium auf 0.9.2 aktualisieren: sodium-fabric-0.9.1+mc26.2.jar wird durch sodium-fabric-0.9.2+mc26.2.jar ersetzt"},
		},
		Konflikte: []fensterapi.ClientModKonflikt{{ID: "lodsync", Name: "Wanderwelt Fernsicht", Art: "nicht_verfuegbar", Text: "Für Minecraft 26.2 noch nicht verfügbar."}},
		Warnungen: []string{"Die Version von Iris Shaders in deinem Ordner ist zu alt."},
		Frage: "wanderwelt ändert im Mods-Ordner C:\\Users\\Lukas\\AppData\\Roaming\\.minecraft\\mods:\n- Der Ordner wird angelegt.\n" +
			"- Iris Shaders 1.11.4+26.2 installieren → iris-fabric-1.11.4+mc26.2_wanderwelt.jar (2,7 MB) – der Dateiname ist schon belegt, deshalb mit Suffix _wanderwelt\n" +
			"- Sodium auf 0.9.2 aktualisieren: sodium-fabric-0.9.1+mc26.2.jar wird durch sodium-fabric-0.9.2+mc26.2.jar ersetzt\n\n" +
			"Download: 4,5 MB.\n\nAndere Dateien im Ordner fasst wanderwelt nicht an.\n" +
			"- Wanderwelt Fernsicht: Für Minecraft 26.2 noch nicht verfügbar.\n- Achtung: Die Version von Iris Shaders in deinem Ordner ist zu alt.",
	}
}

// ---- Attrappe der Instanz ----

type modsQuelleAttrappe struct {
	aktionsQuelle
	mu      sync.Mutex
	z       *fensterapi.Zustand
	m       *fensterapi.ClientMods
	getErr  error
	holen   []bool                                 // neu-Wunsch je GET
	plaene  []fensterapi.ClientModsAuswahl         // je Plan-Anfrage
	anw     []string                               // je Anwenden die PlanID
	plan    func(n int) *fensterapi.ClientModsPlan // n: 1-basiert
	planErr error
	anwErr  error
}

func (q *modsQuelleAttrappe) Zustand(context.Context) (*fensterapi.Zustand, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.z == nil {
		return nil, nil
	}
	c := *q.z
	return &c, nil
}

func (q *modsQuelleAttrappe) ClientMods(_ context.Context, neu bool) (*fensterapi.ClientMods, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.holen = append(q.holen, neu)
	return q.m, q.getErr
}

func (q *modsQuelleAttrappe) ClientModsPlan(_ context.Context, ausw fensterapi.ClientModsAuswahl) (*fensterapi.ClientModsPlan, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.plaene = append(q.plaene, ausw)
	if q.planErr != nil {
		return nil, q.planErr
	}
	n := len(q.plaene)
	if q.plan != nil {
		return q.plan(n), nil
	}
	return beispielModsPlan(fmt.Sprintf("plan-%d", n)), nil
}

func (q *modsQuelleAttrappe) ClientModsAnwenden(_ context.Context, planID string) (*fensterapi.ClientModAktion, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.anw = append(q.anw, planID)
	if q.anwErr != nil {
		return nil, q.anwErr
	}
	return &fensterapi.ClientModAktion{Laeuft: true, Gesamt: -1}, nil
}

func (q *modsQuelleAttrappe) gets() []bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]bool(nil), q.holen...)
}

func (q *modsQuelleAttrappe) planAnfragen() []fensterapi.ClientModsAuswahl {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]fensterapi.ClientModsAuswahl(nil), q.plaene...)
}

func (q *modsQuelleAttrappe) anwendungen() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]string(nil), q.anw...)
}

// modsTest ist eine Oberfläche im Reiter Client mit geladener Mod-Bibliothek.
type modsTest struct {
	*bedienTest
	q   *modsQuelleAttrappe
	mod *modsAnsicht
}

var gutesProfil = fensterapi.ClientWahl{Launcher: "standard", ProfilID: "wanderwelt", ProfilName: "wanderwelt",
	ModsOrdner: `C:\Users\Lukas\AppData\Roaming\.minecraft\mods`, Pruefung: fensterapi.ClientPruefungOK}

func neuerModsTest(t *testing.T, m *fensterapi.ClientMods, live func(*fensterapi.ClientMods)) *modsTest {
	t.Helper()
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	z := beispielZustand(jetzt, false, false)
	z.ClientWahl = gutesProfil
	if m != nil {
		z.ClientMods = beispielModsLive(m)
	}
	if live != nil {
		live(&z.ClientMods)
	}
	e := beispielClientErkennung(beispielStandardLauncher(), nil, nil)
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z, client: clientDaten{e: e, ab: jetzt}, mods: modsDaten{m: m, ab: jetzt, nr: 1}}, reiterMods)
	q := &modsQuelleAttrappe{z: z, m: m}
	b.u.d.c = q
	mt := &modsTest{bedienTest: b, q: q, mod: &b.u.modsS.mods}
	mt.bild()
	return mt
}

// bild zeichnet in einem hohen Fenster, damit alle Karten im Bild (und damit
// per Tastatur erreichbar) sind.
func (b *modsTest) bild() {
	gtx := testKontext(&b.ops, image.Pt(900, 3000), 1, b.jetzt)
	gtx.Source = b.r.Source()
	b.u.layout(gtx)
	b.r.Frame(&b.ops)
}

// klickFokus bringt den Fokus per Tab auf tag und klickt (wie mit der Tastatur).
func (b *modsTest) klickFokus(tag any) bool {
	for range 120 {
		if b.r.Source().Focused(tag) {
			b.r.ClickFocus()
			b.bild()
			return true
		}
		b.r.MoveFocus(key.FocusForward)
		b.bild()
	}
	return false
}

// erreichbar liefert die Namen der tags, die der Fokus in n Tab-Schritten erreicht.
func (b *modsTest) erreichbar(tags map[string]any, n int) map[string]bool {
	out := map[string]bool{}
	for range n {
		b.r.MoveFocus(key.FocusForward)
		b.bild()
		for name, tag := range tags {
			if b.r.Source().Focused(tag) {
				out[name] = true
			}
		}
	}
	return out
}

func (b *modsTest) warteDialog() {
	b.t.Helper()
	warteBis(b.t, "Rückfrage", func() bool { b.u.d.abarbeiten(); return b.u.rf != nil })
	b.bild()
}

func (b *modsTest) warteOhnePlan() {
	b.t.Helper()
	warteBis(b.t, "Plan zurück", func() bool { b.u.d.abarbeiten(); return !b.mod.planWartet })
	b.bild()
}

// ---- Datenschicht ----

// Die Auswertung wird nur bei sichtbarem Reiter Client geholt: einmal beim
// Öffnen, NICHT im Takt des Zustands, erneut beim erneuten Öffnen des Reiters,
// auf „Neu einlesen“ (neu=1), nach einem Profilwechsel und einmal nach dem
// Ende einer Änderung. Ein Fehler lässt den letzten guten Stand stehen.
func TestModsHolenNichtImTakt(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	m := beispielModsAnsicht(jetzt)
	z := beispielZustand(jetzt, false, false)
	z.ClientWahl = gutesProfil
	z.ClientMods = beispielModsLive(m)
	q := &modsQuelleAttrappe{z: z, m: m}
	d := neueDaten(func() error { return nil }, nil)
	d.c = q
	d.s = schnappschuss{verb: verbunden, runde: 1, z: z}
	ctx := t.Context()

	// Einmal nach dem Start, auch auf einem anderen Reiter (der Punkt am
	// Reiter „Mods“ braucht den Stand), danach nie im Takt.
	d.setzeReiter(reiterLog)
	d.runde(ctx)
	warteBis(t, "Auswertung nach dem Start", func() bool { return d.lesen().mods.m != nil })
	if got := q.gets(); len(got) != 1 || got[0] {
		t.Fatalf("nach dem Start: %v, erwartet ein Aufruf ohne neu", got)
	}
	for range 20 {
		d.runde(ctx)
	}
	time.Sleep(30 * time.Millisecond)
	if n := len(q.gets()); n != 1 {
		t.Fatalf("im Takt geholt: %d Aufrufe", n)
	}
	// Beim Öffnen des Reiters „Mods“ noch einmal.
	d.setzeReiter(reiterMods)
	d.runde(ctx)
	warteBis(t, "Öffnen des Reiters", func() bool { return len(q.gets()) == 2 })
	warteBis(t, "fertig", func() bool { return !d.lesen().mods.laeuft })
	for range 20 {
		d.runde(ctx)
	}
	time.Sleep(30 * time.Millisecond)
	if n := len(q.gets()); n != 2 {
		t.Fatalf("im Takt geholt: %d Aufrufe", n)
	}
	// „Neu einlesen“.
	d.modsNeuLaden()
	d.runde(ctx)
	warteBis(t, "neu einlesen", func() bool { return len(q.gets()) == 3 })
	if got := q.gets(); !got[2] {
		t.Errorf("Neu einlesen ohne neu=1: %v", got)
	}
	warteBis(t, "fertig", func() bool { return !d.lesen().mods.laeuft })
	// Reiter verlassen und wieder öffnen.
	d.setzeReiter(reiterLog)
	d.setzeReiter(reiterMods)
	d.runde(ctx)
	warteBis(t, "erneutes Öffnen", func() bool { return len(q.gets()) == 4 })
	warteBis(t, "fertig", func() bool { return !d.lesen().mods.laeuft })
	// Profilwechsel: wieder holen, danach nicht mehr.
	q.mu.Lock()
	z2 := *q.z
	z2.ClientWahl.ProfilID, z2.ClientWahl.ModsOrdner = "anderes", `D:\Spiele\anderes\mods`
	q.z = &z2
	q.mu.Unlock()
	d.runde(ctx)
	warteBis(t, "Profilwechsel", func() bool { return len(q.gets()) == 5 })
	warteBis(t, "fertig", func() bool { return !d.lesen().mods.laeuft })
	for range 10 {
		d.runde(ctx)
	}
	time.Sleep(30 * time.Millisecond)
	if n := len(q.gets()); n != 5 {
		t.Fatalf("nach dem Profilwechsel im Takt geholt: %d", n)
	}
	// Eine beendete Änderung: einmal neu auswerten.
	q.mu.Lock()
	z3 := *q.z
	z3.ClientMods.Aktion = fensterapi.ClientModAktion{Fertig: true, Gestartet: jetzt, Beendet: jetzt.Add(time.Second)}
	q.z = &z3
	q.mu.Unlock()
	d.runde(ctx)
	warteBis(t, "nach der Änderung", func() bool { return len(q.gets()) == 6 })
	warteBis(t, "fertig", func() bool { return !d.lesen().mods.laeuft })
	for range 10 {
		d.runde(ctx)
	}
	time.Sleep(30 * time.Millisecond)
	if n := len(q.gets()); n != 6 {
		t.Fatalf("die beendete Änderung löst wiederholt aus: %d", n)
	}
	// Fehler: der letzte gute Stand bleibt.
	q.mu.Lock()
	q.getErr = errors.New("Steuerung antwortet nicht")
	q.mu.Unlock()
	d.modsNeuLaden()
	d.runde(ctx)
	warteBis(t, "Fehler", func() bool { return d.lesen().mods.err != "" })
	if s := d.lesen(); s.mods.m == nil || s.mods.laeuft {
		t.Errorf("nach Fehler: %+v", s.mods)
	}
	// Ein Fehler wiederholt sich nicht im Takt.
	n := len(q.gets())
	for range 10 {
		d.runde(ctx)
	}
	time.Sleep(30 * time.Millisecond)
	if got := len(q.gets()); got != n {
		t.Fatalf("Wiederholung im Takt nach einem Fehler: %d statt %d", got, n)
	}
}

// Eine Quelle ohne Mod-Bibliothek (ältere Instanz) lässt den Reiter leben.
func TestModsAlteQuelle(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	d := neueDaten(func() error { return nil }, nil)
	d.c = &aktionsQuelle{}
	d.s = schnappschuss{verb: verbunden, runde: 1, z: beispielZustand(jetzt, false, false)}
	d.setzeReiter(reiterMods)
	d.runde(t.Context())
	if s := d.lesen(); s.mods.laeuft || s.mods.m != nil {
		t.Fatalf("%+v", s.mods)
	}
	// Plan und Anwenden melden den Grund, statt zu schweigen.
	var got error
	d.modsPlanen(fensterapi.ClientModsAuswahl{}, func(_ *fensterapi.ClientModsPlan, err error) { got = err })
	d.abarbeiten()
	if got == nil || !strings.Contains(got.Error(), "kennt die Mod-Bibliothek noch nicht") {
		t.Fatalf("Fehler %v", got)
	}
}

// ---- Bedienung ----

// Haken setzen → „Änderungen prüfen“ → Plan → Rückfrage → „Durchführen“. Vor
// der Antwort geschieht nichts; Escape und Abbrechen schicken nichts; „Durchführen“
// schickt genau die PlanID DIESES Dialogs (nicht die eines früheren).
func TestModsPlanRueckfrageAnwenden(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	b := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	if v := b.mod.schalterFuer("iris").Value; v {
		t.Fatal("Iris vorgewählt")
	}
	// Per Tastatur: Fokus auf den Schalter von Iris, klicken.
	if !b.klickFokus(b.mod.schalterFuer("iris")) || !b.mod.schalterFuer("iris").Value {
		t.Fatal("Haken für Iris lässt sich nicht setzen")
	}
	if got := b.q.planAnfragen(); len(got) != 0 {
		t.Fatalf("Plan schon beim Haken geholt: %v", got)
	}
	b.mod.pruefen.Click()
	b.bild()
	b.warteDialog()
	pl := b.q.planAnfragen()
	if len(pl) != 1 || strings.Join(pl[0].Gewaehlt, ",") != "fabric-api,sodium,distanthorizons,nvidium,iris" || len(pl[0].Entfernen) != 0 {
		t.Fatalf("Plan-Anfragen %+v", pl)
	}
	for _, want := range []string{"iris-fabric-1.11.4+mc26.2_wanderwelt.jar", "Suffix _wanderwelt", "Der Ordner wird angelegt", "Download: 4,5 MB", "Für Minecraft 26.2 noch nicht verfügbar", "Achtung"} {
		if !strings.Contains(b.u.rf.text, want) {
			t.Errorf("Rückfrage ohne %q:\n%s", want, b.u.rf.text)
		}
	}
	if b.u.rf.gefahr {
		t.Error("Rückfrage ohne Löschen ist als gefährlich gestaltet")
	}
	if got := b.q.anwendungen(); len(got) != 0 {
		t.Fatalf("vor der Antwort angewendet: %v", got)
	}
	// Escape: nichts.
	b.r.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	b.bild()
	if b.u.rf != nil || len(b.q.anwendungen()) != 0 {
		t.Fatalf("Escape: rf=%v anwenden=%v", b.u.rf, b.q.anwendungen())
	}
	// Zweiter Plan, Abbrechen.
	b.mod.pruefen.Click()
	b.bild()
	b.warteDialog()
	b.u.rfNo.Click()
	b.bild()
	if b.u.rf != nil || len(b.q.anwendungen()) != 0 {
		t.Fatalf("Abbrechen: rf=%v anwenden=%v", b.u.rf, b.q.anwendungen())
	}
	// Dritter Plan: bestätigen. Es ist plan-3, nicht plan-1 oder plan-2.
	b.mod.pruefen.Click()
	b.bild()
	b.warteDialog()
	b.u.rfJa.Click()
	b.bild()
	warteBis(t, "anwenden", func() bool { b.u.d.abarbeiten(); return len(b.q.anwendungen()) == 1 })
	if got := b.q.anwendungen(); len(got) != 1 || got[0] != "plan-3" {
		t.Fatalf("Anwenden %v, erwartet genau [plan-3]", got)
	}
	if b.u.rf != nil {
		t.Error("Rückfrage nach Bestätigen noch offen")
	}
}

// Bei einem leeren Plan kommt nur ein Hinweis, kein Dialog; nur wenn Haken
// geändert wurden, wird die (dateilose) Wahl gemerkt, und zwar mit der PlanID
// dieses Plans.
func TestModsLeererPlan(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	leer := func(n int) *fensterapi.ClientModsPlan {
		return &fensterapi.ClientModsPlan{PlanID: fmt.Sprintf("leer-%d", n), Ordner: `C:\m\mods`, Leer: true,
			Konflikte: []fensterapi.ClientModKonflikt{{ID: "iris", Name: "Iris Shaders", Art: "andere_version", Text: "Andere Version vorhanden (v1.7.0)."}},
			Frage:     "Im Mods-Ordner gibt es nichts zu ändern.\n- Iris Shaders: Andere Version vorhanden (v1.7.0)."}
	}
	b := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	b.q.plan = leer
	// Keine Haken geändert: nur Hinweis, nichts geschickt.
	b.mod.pruefen.Click()
	b.bild()
	b.warteOhnePlan()
	if b.u.rf != nil {
		t.Fatal("Dialog bei leerem Plan")
	}
	if !strings.Contains(b.mod.hinweis, "nichts zu ändern") || !b.mod.hinweisWarn {
		t.Errorf("Hinweis %q (warn=%v)", b.mod.hinweis, b.mod.hinweisWarn)
	}
	time.Sleep(30 * time.Millisecond)
	if got := b.q.anwendungen(); len(got) != 0 {
		t.Fatalf("leerer Plan ohne geänderte Haken angewendet: %v", got)
	}
	// Haken geändert (Nvidium aus): kein Dialog, aber die Wahl wird gemerkt.
	b.mod.schalterFuer("nvidium").Value = false
	b.bild()
	b.mod.pruefen.Click()
	b.bild()
	b.warteOhnePlan()
	if b.u.rf != nil {
		t.Fatal("Dialog bei leerem Plan mit geänderten Haken")
	}
	warteBis(t, "merken", func() bool { b.u.d.abarbeiten(); return len(b.q.anwendungen()) == 1 })
	if got := b.q.anwendungen(); got[0] != "leer-2" {
		t.Errorf("PlanID %v", got)
	}
	if !strings.Contains(b.mod.hinweis, "Auswahl ist gemerkt") {
		t.Errorf("Hinweis %q", b.mod.hinweis)
	}
	if got := b.q.planAnfragen()[1].Gewaehlt; strings.Contains(strings.Join(got, ","), "nvidium") {
		t.Errorf("Nvidium trotz ausgeschaltetem Haken gewählt: %v", got)
	}
	// Ein Plan, der „Leer“ sagt, aber Aktionen trägt, ist nicht leer: Dialog.
	b2 := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	b2.q.plan = func(n int) *fensterapi.ClientModsPlan {
		p := beispielModsPlan("widerspruch")
		p.Leer = true
		return p
	}
	b2.mod.pruefen.Click()
	b2.bild()
	b2.warteDialog()
	if len(b2.q.anwendungen()) != 0 {
		t.Fatalf("widersprüchlicher Plan ohne Rückfrage angewendet: %v", b2.q.anwendungen())
	}
}

// Gesperrt ist gesperrt: laufende Änderung, kein Profil, nicht gelesen,
// nicht wählbare Einträge – Haken ändern sich nicht, Knöpfe schicken nichts.
func TestModsGesperrtAendertNichts(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	ohneProfil := func() *fensterapi.ClientMods {
		m := beispielModsAnsicht(jetzt)
		m.Verfuegbar, m.Gelesen = false, false
		return m
	}
	cases := []struct {
		name string
		m    *fensterapi.ClientMods
		live func(*fensterapi.ClientMods)
	}{
		{"Änderung läuft", beispielModsAnsicht(jetzt), func(l *fensterapi.ClientMods) {
			l.Aktion = fensterapi.ClientModAktion{Laeuft: true, Schritt: 1, Schritte: 2, Gesamt: -1, Gestartet: jetzt}
		}},
		{"kein Profil", ohneProfil(), func(l *fensterapi.ClientMods) { l.Verfuegbar = false }},
		{"Profil gewechselt (veraltet)", beispielModsAnsicht(jetzt), func(l *fensterapi.ClientMods) { l.Veraltet = true }},
		{"noch nicht gelesen", func() *fensterapi.ClientMods { m := beispielModsAnsicht(jetzt); m.Gelesen = false; return m }(), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := neuerModsTest(t, c.m, c.live)
			vorher := map[string]bool{}
			for _, e := range c.m.Eintraege {
				vorher[e.ID] = b.mod.schalterFuer(e.ID).Value
			}
			// Per Tab ist keiner der Haken erreichbar; gesperrte Knöpfe nehmen den Klick nicht an.
			tags := map[string]any{}
			for _, e := range c.m.Eintraege {
				tags["Haken "+e.ID] = b.mod.schalterFuer(e.ID)
			}
			for name := range b.erreichbar(tags, 40) {
				t.Errorf("%s per Tastatur erreichbar", name)
			}
			b.klickFokus(&b.mod.pruefen)
			b.klickFokus(b.mod.entfernenFuer("fabric-api"))
			b.mod.pruefen.Click()
			b.mod.neu.Click()
			for _, e := range c.m.Eintraege {
				b.mod.entfernenFuer(e.ID).Click()
			}
			b.bild()
			b.bild()
			time.Sleep(30 * time.Millisecond)
			b.u.d.abarbeiten()
			if got := b.q.planAnfragen(); len(got) != 0 {
				t.Errorf("Plan geholt: %v", got)
			}
			if got := b.q.anwendungen(); len(got) != 0 {
				t.Errorf("angewendet: %v", got)
			}
			if b.u.rf != nil {
				t.Error("Rückfrage geöffnet")
			}
			// „Neu einlesen“ bleibt bis auf die laufende Änderung möglich.
			if neu, soll := b.u.d.lesen().mods.neu, c.name != "Änderung läuft"; neu != soll {
				t.Errorf("„Neu einlesen“ verlangt=%v, erwartet %v", neu, soll)
			}
			for _, e := range c.m.Eintraege {
				if b.mod.schalterFuer(e.ID).Value != vorher[e.ID] {
					t.Errorf("%s: Haken verändert", e.ID)
				}
			}
		})
	}
	// Ein nicht wählbarer Eintrag (lodsync) bleibt auch bei freier Bibliothek gesperrt.
	b := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	if len(b.erreichbar(map[string]any{"lodsync": b.mod.schalterFuer("lodsync")}, 40)) != 0 {
		t.Error("nicht wählbarer Schalter per Tastatur erreichbar")
	}
	b.mod.schalterFuer("lodsync").Value = true // etwa aus einem alten Wunsch
	b.bild()
	if got := b.mod.gewaehlt(b.u.d.s.mods.m, ""); strings.Contains(strings.Join(got, ","), "lodsync") {
		t.Errorf("nicht wählbarer Eintrag in der Auswahl: %v", got)
	}
}

// Während der Plan geholt wird und nach „Durchführen“, bis der Zustand die
// Änderung zeigt, ist alles gesperrt; ohne Antwort der Instanz endet die
// Sperre nach modsAnfahrt.
func TestModsSperreNachDurchfuehren(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	b := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	if s := b.mod.sicht(b.u, b.u.d.lesen()); !s.aenderbar {
		t.Fatal("Ausgangslage nicht änderbar")
	}
	start := time.Now()
	b.u.d.mu.Lock()
	b.u.d.jetzt = func() time.Time { return start }
	b.u.d.mu.Unlock()
	b.mod.pruefen.Click()
	b.bild()
	b.warteDialog()
	b.u.rfJa.Click()
	b.bild()
	warteBis(t, "anwenden", func() bool { b.u.d.abarbeiten(); return len(b.q.anwendungen()) == 1 })
	b.bild()
	s := b.u.d.lesen()
	if sicht := b.mod.sicht(b.u, s); !sicht.sperre || sicht.aenderbar {
		t.Fatalf("nicht gesperrt nach Durchführen: %+v", sicht)
	}
	// Der Zustand zeigt die laufende Änderung: weiter gesperrt (jetzt durch Laeuft).
	b.u.d.mu.Lock()
	b.u.d.s.z.ClientMods.Aktion = fensterapi.ClientModAktion{Laeuft: true, Schritt: 1, Schritte: 2, Gesamt: -1, Gestartet: start.Add(time.Second)}
	b.u.d.mu.Unlock()
	b.bild()
	if sicht := b.mod.sicht(b.u, b.u.d.lesen()); !sicht.sperre || sicht.aenderbar {
		t.Fatalf("nicht gesperrt während der Änderung: %+v", sicht)
	}
	// Ende: nicht mehr gesperrt.
	b.u.d.mu.Lock()
	b.u.d.s.z.ClientMods.Aktion = fensterapi.ClientModAktion{Fertig: true, Schritt: 2, Schritte: 2, Gesamt: -1, Gestartet: start.Add(time.Second), Beendet: start.Add(5 * time.Second)}
	b.u.d.mu.Unlock()
	b.bild()
	if sicht := b.mod.sicht(b.u, b.u.d.lesen()); sicht.sperre || !sicht.aenderbar {
		t.Fatalf("nach dem Ende noch gesperrt: %+v", sicht)
	}

	// Ohne jede Antwort des Zustands: Sperre endet nach modsAnfahrt.
	b2 := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	b2.u.d.mu.Lock()
	b2.u.d.jetzt = func() time.Time { return start }
	b2.u.d.mu.Unlock()
	b2.mod.anwenden(b2.u, "x")
	warteBis(t, "anwenden", func() bool { b2.u.d.abarbeiten(); return len(b2.q.anwendungen()) == 1 })
	if sicht := b2.mod.sicht(b2.u, b2.u.d.lesen()); !sicht.sperre {
		t.Fatal("keine Sperre nach Durchführen")
	}
	b2.u.d.mu.Lock()
	b2.u.d.jetzt = func() time.Time { return start.Add(modsAnfahrt + time.Second) }
	b2.u.d.mu.Unlock()
	if sicht := b2.mod.sicht(b2.u, b2.u.d.lesen()); sicht.sperre {
		t.Fatal("Sperre endet nie")
	}
}

// „Datei entfernen“ ist eine eigene, ausdrückliche Aktion je eigener Datei: Sie
// fragt den Plan mit Entfernen=[id] (und der Auswahl ohne diesen Eintrag),
// die Rückfrage ist als gefährlich gestaltet, mitgenutzte und nicht installierte
// Einträge haben den Knopf nicht.
func TestModsEntfernen(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	b := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	b.q.plan = func(n int) *fensterapi.ClientModsPlan {
		return &fensterapi.ClientModsPlan{PlanID: fmt.Sprintf("entf-%d", n), Ordner: `C:\m\mods`, Aktionen: []fensterapi.ClientModPlanAktion{
			{Art: fensterapi.ClientModEntfernen, ID: "iris", Name: "Iris Shaders", Von: "iris-1.7.0.jar", Text: "Iris Shaders entfernen: iris-1.7.0.jar wird gelöscht"}},
			Frage: "wanderwelt ändert im Mods-Ordner C:\\m\\mods:\n- Iris Shaders entfernen: iris-1.7.0.jar wird gelöscht"}
	}
	// Nur Einträge mit eigener Datei haben den Knopf: fabric-api (eigen), sodium (Update).
	for id, want := range map[string]bool{"fabric-api": true, "sodium": true, "distanthorizons": false, "nvidium": false, "iris": false, "lodsync": false} {
		if got := modsEntfernbar(b.u.d.s.mods.m.Eintraege[indexVon(b.u.d.s.mods.m, id)]); got != want {
			t.Errorf("%s: entfernbar=%v, erwartet %v", id, got, want)
		}
	}
	// Entfernt wird Fabric API (eigene Datei).
	if !b.klickFokus(b.mod.entfernenFuer("fabric-api")) {
		t.Fatal("Knopf „Datei entfernen“ nicht per Tastatur erreichbar")
	}
	b.warteDialog()
	pl := b.q.planAnfragen()
	if len(pl) != 1 || strings.Join(pl[0].Entfernen, ",") != "fabric-api" || strings.Contains(strings.Join(pl[0].Gewaehlt, ","), "fabric-api") {
		t.Fatalf("Plan-Anfrage %+v", pl)
	}
	if !b.u.rf.gefahr || !strings.Contains(b.u.rf.ja, "löschen") {
		t.Errorf("Rückfrage nicht als Löschen gestaltet: %+v", b.u.rf)
	}
	if len(b.q.anwendungen()) != 0 {
		t.Fatal("vor der Antwort angewendet")
	}
	b.u.rfJa.Click()
	b.bild()
	warteBis(t, "anwenden", func() bool { b.u.d.abarbeiten(); return len(b.q.anwendungen()) == 1 })
	if got := b.q.anwendungen(); got[0] != "entf-1" {
		t.Errorf("PlanID %v", got)
	}
	// Ohne Klick auf den Knopf wird nie entfernt: Der normale Plan trägt kein Entfernen.
	b2 := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	b2.mod.schalterFuer("fabric-api").Value = false
	b2.bild()
	b2.mod.pruefen.Click()
	b2.bild()
	b2.warteDialog()
	if pl := b2.q.planAnfragen(); len(pl) != 1 || len(pl[0].Entfernen) != 0 {
		t.Fatalf("Ausschalten wurde zum Entfernen: %+v", pl)
	}
}

func indexVon(m *fensterapi.ClientMods, id string) int {
	for i, e := range m.Eintraege {
		if e.ID == id {
			return i
		}
	}
	return -1
}

// Fehler von Plan und Durchführen stehen da; nach einem Fehler beim Durchführen
// ist nichts mehr gesperrt.
func TestModsFehler(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	b := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	b.q.planErr = errors.New("Der Mods-Ordner lässt sich nicht auswerten: Zugriff verweigert")
	b.mod.pruefen.Click()
	b.bild()
	b.warteOhnePlan()
	if b.u.rf != nil || !strings.Contains(b.mod.fehler, "Zugriff verweigert") {
		t.Fatalf("rf=%v fehler=%q", b.u.rf, b.mod.fehler)
	}
	if s := b.mod.sicht(b.u, b.u.d.lesen()); !s.aenderbar {
		t.Error("nach Plan-Fehler gesperrt")
	}
	// Durchführen scheitert (Plan zu alt).
	b.q.planErr = nil
	b.q.anwErr = errors.New("Diese Rückfrage gilt nicht (mehr). Bitte neu auswählen.")
	b.mod.pruefen.Click()
	b.bild()
	b.warteDialog()
	b.u.rfJa.Click()
	b.bild()
	warteBis(t, "Fehler", func() bool { b.u.d.abarbeiten(); return b.mod.fehler != "" })
	if !strings.Contains(b.mod.fehler, "gilt nicht (mehr)") || !b.mod.gestartet.IsZero() {
		t.Fatalf("fehler=%q gestartet=%v", b.mod.fehler, b.mod.gestartet)
	}
	if s := b.mod.sicht(b.u, b.u.d.lesen()); !s.aenderbar {
		t.Error("nach Fehler beim Durchführen gesperrt")
	}
	// Neue Rückfrage räumt den Fehler weg.
	b.q.anwErr = nil
	b.mod.pruefen.Click()
	b.bild()
	if b.mod.fehler != "" {
		t.Errorf("alter Fehler bleibt: %q", b.mod.fehler)
	}
	b.warteDialog()
}

// Die Haken springen nicht zurück, solange keine neue Auswertung da ist; mit
// einer neuen Auswertung (nr) gilt wieder der gespeicherte Wunsch.
func TestModsHakenUndAuswertung(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	b := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	if !b.mod.schalterFuer("fabric-api").Value || b.mod.schalterFuer("iris").Value {
		t.Fatalf("Ausgangshaken falsch")
	}
	b.mod.schalterFuer("fabric-api").Value, b.mod.schalterFuer("iris").Value = false, true
	for range 3 {
		b.bild()
	}
	if b.mod.schalterFuer("fabric-api").Value || !b.mod.schalterFuer("iris").Value {
		t.Fatal("Haken sprangen ohne neue Auswertung zurück")
	}
	if n := b.mod.anzahlGeaendert(b.u.d.s.mods.m); n != 2 {
		t.Errorf("geändert: %d", n)
	}
	b.u.d.mu.Lock()
	b.u.d.s.mods.nr++
	b.u.d.mu.Unlock()
	b.bild()
	if !b.mod.schalterFuer("fabric-api").Value || b.mod.schalterFuer("iris").Value {
		t.Error("Haken nach neuer Auswertung nicht zurückgesetzt")
	}
	if n := b.mod.anzahlGeaendert(b.u.d.s.mods.m); n != 0 {
		t.Errorf("geändert nach Auswertung: %d", n)
	}
}

// „Neu einlesen“ verlangt eine frische Auswertung und räumt Meldungen auf;
// beim Lesen ist der Knopf gesperrt.
func TestModsNeuEinlesen(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	b := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	b.mod.fehler, b.mod.hinweis = "alt", "alt"
	b.mod.neu.Click()
	b.bild()
	if !b.u.d.lesen().mods.neu || b.mod.fehler != "" || b.mod.hinweis != "" {
		t.Fatalf("neu=%v fehler=%q hinweis=%q", b.u.d.lesen().mods.neu, b.mod.fehler, b.mod.hinweis)
	}
	b.u.d.mu.Lock()
	b.u.d.s.mods.neu, b.u.d.s.mods.laeuft = false, true
	b.u.d.mu.Unlock()
	b.mod.neu.Click()
	b.bild()
	b.bild()
	if b.u.d.lesen().mods.neu {
		t.Error("Wunsch trotz laufender Auswertung")
	}
}

// Tastatur: Haken wählbarer Einträge und die Knöpfe sind per Tab erreichbar,
// nicht wählbare Einträge nicht; die Reihenfolge folgt der Anzeige.
func TestModsTabFolge(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	b := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	tags := map[string]any{
		"Neu einlesen": &b.mod.neu,
		"Fabric API":   b.mod.schalterFuer("fabric-api"),
		"Entfernen FA": b.mod.entfernenFuer("fabric-api"),
		"Sodium":       b.mod.schalterFuer("sodium"),
		"Entfernen So": b.mod.entfernenFuer("sodium"),
		"DH":           b.mod.schalterFuer("distanthorizons"),
		"Entfernen DH": b.mod.entfernenFuer("distanthorizons"),
		"Nvidium":      b.mod.schalterFuer("nvidium"),
		"Iris":         b.mod.schalterFuer("iris"),
		"lodsync":      b.mod.schalterFuer("lodsync"),
		"Prüfen":       &b.mod.pruefen,
	}
	var reihe []string
	gesehen := map[string]bool{}
	for range 80 {
		b.r.MoveFocus(key.FocusForward)
		b.bild()
		for name, tag := range tags {
			if b.r.Source().Focused(tag) && !gesehen[name] {
				gesehen[name] = true
				reihe = append(reihe, name)
			}
		}
	}
	want := []string{"Neu einlesen", "Fabric API", "Entfernen FA", "Sodium", "Entfernen So", "DH", "Nvidium", "Iris", "Prüfen"}
	if strings.Join(reihe, ",") != strings.Join(want, ",") {
		t.Fatalf("Tab-Folge %v, erwartet %v", reihe, want)
	}
}

// Eine lange Rückfrage scrollt, und die Knöpfe bleiben auch im kleinsten
// Fenster sichtbar und per Tastatur erreichbar; Bild-ab scrollt den Text.
func TestModsLangeRueckfrage(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	b := neuerModsTest(t, beispielModsAnsicht(jetzt), nil)
	p := beispielModsPlan("lang")
	var sb strings.Builder
	sb.WriteString(p.Frage)
	for i := range 40 {
		fmt.Fprintf(&sb, "\n- Mod Nummer %d installieren → mod-nummer-%d-1.0.jar (1 MB)", i, i)
	}
	p.Frage = sb.String()
	b.mod.planErhalten(b.u, p, true)
	var ops op.Ops
	bild := func() layout.Dimensions {
		gtx := testKontext(&ops, image.Pt(720, 520), 1, b.jetzt)
		gtx.Source = b.r.Source()
		d := b.u.layout(gtx)
		b.r.Frame(&ops)
		return d
	}
	bild()
	bild()
	// Der Rückfrage-Text ist höher als sein Platz: die Liste scrollt.
	if b.u.rfListe.Position.First != 0 {
		t.Fatal("Rückfrage beginnt nicht oben")
	}
	b.r.Queue(key.Event{Name: key.NamePageDown, State: key.Press})
	bild()
	bild()
	if b.u.rfListe.Position.First == 0 && b.u.rfListe.Position.Offset == 0 {
		t.Error("Bild-ab scrollt die Rückfrage nicht")
	}
	// Die Knöpfe sind per Tab erreichbar.
	b.r.MoveFocus(key.FocusForward)
	bild()
	if !b.r.Source().Focused(&b.u.rfNo) && !b.r.Source().Focused(&b.u.rfJa) {
		t.Error("Knöpfe der langen Rückfrage nicht erreichbar")
	}
	// Eine neue Rückfrage beginnt wieder oben.
	b.u.frage(rueckfrage{titel: "x", text: "y", ja: "Ja"})
	if b.u.rfListe.Position.First != 0 || b.u.rfListe.Position.Offset != 0 {
		t.Errorf("neue Rückfrage nicht oben: %+v", b.u.rfListe.Position)
	}
}

// ---- Darstellung ----

// Alle Beispielzustände passen in jede Breite ohne Überlauf: Keine Karte ist
// breiter als der Platz, auch nicht bei langen Namen und Pfaden.
func TestModsKartenPassenInDieBreite(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	var ops op.Ops
	for _, c := range beispielModsAnsichten(jetzt) {
		for _, breite := range []int{260, 400, 720, 900} {
			s := schnappschuss{verb: verbunden, runde: 1, z: c.z, mods: c.d, client: clientDaten{e: beispielClientErkennung(beispielStandardLauncher(), nil, nil), ab: jetzt}}
			a := ansicht{s: s, reiter: reiterMods, vorher: c.vorher}
			u := testOberflaeche(t, false, a, jetzt)
			// Erst ein Bild, damit abgleichen die Haken setzt.
			gtx := testKontext(&ops, image.Pt(breite, 700), 1, jetzt)
			u.modsS.mods.abgleichen(gtx, u, s)
			for i, k := range u.modsS.mods.karten(u, s) {
				g := testKontext(&ops, image.Pt(breite, 3000), 1, jetzt)
				g.Constraints = layout.Constraints{Max: image.Pt(breite, 3000)}
				d := k(g)
				if d.Size.X > breite {
					t.Errorf("%s: Karte %d bei %d px Breite %d px breit", c.name, i, breite, d.Size.X)
				}
			}
		}
	}
}

func TestModsGruppen(t *testing.T) {
	es := []fensterapi.ClientModEintrag{
		{ID: "a", Kategorie: "wanderwelt"}, {ID: "b", Kategorie: "unbekannt"}, {ID: "c", Kategorie: "kern"}, {ID: "d", Kategorie: "shader"},
		{ID: "e", Kategorie: "kern"}, {ID: "f", Kategorie: "render"},
	}
	var got []string
	for _, g := range modsGruppen(es) {
		var ids []string
		for _, e := range g.eintraege {
			ids = append(ids, e.ID)
		}
		got = append(got, g.name+":"+strings.Join(ids, ""))
	}
	want := "KERN:ce DARSTELLUNG:f SHADER:d WANDERWELT:a WEITERE:b"
	if strings.Join(got, " ") != want {
		t.Errorf("Gruppen %v, erwartet %s", got, want)
	}
	if n := len(modsGruppen(nil)); n != 0 {
		t.Errorf("leerer Katalog: %d Gruppen", n)
	}
}

func TestModsTexte(t *testing.T) {
	// Fallback der Rückfrage ohne Frage-Text der Instanz.
	p := beispielModsPlan("x")
	p.Frage = ""
	txt := planFrage(p)
	for _, want := range []string{p.Ordner, "Der Ordner wird angelegt", "Suffix _wanderwelt", "4 MB", "fasst wanderwelt nicht an", "Achtung: Die Version", "Wanderwelt Fernsicht: Für Minecraft"} {
		if !strings.Contains(txt, want) {
			t.Errorf("Fallback-Rückfrage ohne %q:\n%s", want, txt)
		}
	}
	p.Frage = "Text der Instanz"
	if planFrage(p) != "Text der Instanz" {
		t.Error("Text der Instanz wird nicht verwendet")
	}
	// Fortschritt.
	if a, ok := modsAnteil(fensterapi.ClientModAktion{Gesamt: 100, Bytes: 25}); !ok || a != 0.25 {
		t.Errorf("Anteil nach Bytes: %v %v", a, ok)
	}
	if a, ok := modsAnteil(fensterapi.ClientModAktion{Gesamt: -1, Schritt: 3, Schritte: 4}); !ok || a != 0.5 {
		t.Errorf("Anteil nach Schritten: %v %v", a, ok)
	}
	if _, ok := modsAnteil(fensterapi.ClientModAktion{Gesamt: -1}); ok {
		t.Error("Anteil ohne Angaben")
	}
	if got := modsSchritt(fensterapi.ClientModAktion{Schritt: 9, Schritte: 5}); got != " – Schritt 5 von 5" {
		t.Errorf("Schritt %q", got)
	}
	if got := modsBytes(fensterapi.ClientModAktion{Bytes: 12 << 20, Gesamt: 27 << 20}); got != "12 MB von 27 MB geladen" {
		t.Errorf("Bytes %q", got)
	}
	// Gebraucht von: Nvidium → Sodium → Fabric API (auch über mehrere Stufen).
	jetzt := time.Now()
	m := beispielModsAnsicht(jetzt)
	var v modsAnsicht
	for _, e := range m.Eintraege {
		v.schalterFuer(e.ID).Value = e.ID == "nvidium"
	}
	g := v.gebrauchtVon(m)
	if strings.Join(g["sodium"], ",") != "Nvidium" || strings.Join(g["fabric-api"], ",") != "Sodium" {
		t.Errorf("gebraucht von: %v", g)
	}
	if len(g["nvidium"]) != 0 {
		t.Errorf("Nvidium wird von niemandem gebraucht: %v", g["nvidium"])
	}
}
