package changelog

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Die eingebettete Datei muss ohne Probleme lesbar sein und alle Regeln der
// Pflege einhalten (Format, Reihenfolge, keine verbotenen Muster).
func TestEingebauteDateiIstGueltig(t *testing.T) {
	vs, probleme := Parse(Quelle())
	for _, p := range probleme {
		t.Errorf("CHANGELOG.md: %v", p)
	}
	for _, p := range Pruefe(vs) {
		t.Errorf("CHANGELOG.md: %v", p)
	}
	if len(vs) < 12 {
		t.Errorf("nur %d Versionen; 0.1.0 bis 0.1.11 sollen drinstehen", len(vs))
	}
	if got := Eingebaut(); len(got) != len(vs) {
		t.Errorf("Eingebaut: %d Versionen, Parse: %d", len(got), len(vs))
	}
}

// Beim Taggen muss die Version im Changelog stehen. Der Release-Ablauf setzt
// WANDERWELT_RELEASE_VERSION (ohne „v“); ohne die Variable läuft der Test
// nicht mit (er prüft sonst nur, was beim Taggen noch fehlen darf).
func TestReleaseVersionImChangelog(t *testing.T) {
	v := strings.TrimPrefix(strings.TrimSpace(os.Getenv("WANDERWELT_RELEASE_VERSION")), "v")
	if v == "" {
		t.Skip("WANDERWELT_RELEASE_VERSION nicht gesetzt (nur beim Taggen)")
	}
	if _, ok := ParseNummer(v); !ok {
		t.Fatalf("WANDERWELT_RELEASE_VERSION=%q ist keine Version der Form 1.2.3", v)
	}
	vs := Eingebaut()
	if !Enthaelt(vs, v) {
		t.Fatalf("Version %s fehlt in internal/starter/changelog/CHANGELOG.md: erst den Eintrag schreiben, dann taggen", v)
	}
	if vs[0].Nummer != v {
		t.Errorf("Die neueste Version im Changelog ist %s, nicht %s; der Eintrag gehört nach oben", vs[0].Nummer, v)
	}
}

func TestParseGueltig(t *testing.T) {
	vs, probleme := Parse(`# Titel

Vorspann mit - Neu: nichts
## 1.2.0 – 2026-03-04
- Neu: Etwas: mit Doppelpunkt
- Besser: Zweites

## 1.1.3 - 2026-02-01
- Behoben: Mit ASCII-Strich
`)
	if len(probleme) != 0 {
		t.Fatalf("Probleme: %v", probleme)
	}
	if len(vs) != 2 {
		t.Fatalf("%d Versionen: %+v", len(vs), vs)
	}
	a := vs[0]
	if a.Nummer != "1.2.0" || !a.Datum.Equal(time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)) || len(a.Eintraege) != 2 {
		t.Errorf("erste Version: %+v", a)
	}
	if a.Eintraege[0] != (Eintrag{Art: Neu, Text: "Etwas: mit Doppelpunkt"}) || a.Eintraege[1].Art != Besser {
		t.Errorf("Einträge: %+v", a.Eintraege)
	}
	if vs[1].Nummer != "1.1.3" || vs[1].Eintraege[0].Art != Behoben {
		t.Errorf("zweite Version: %+v", vs[1])
	}
	if p := Pruefe(vs); len(p) != 0 {
		t.Errorf("Pruefe: %v", p)
	}
}

func TestParseLeereDatei(t *testing.T) {
	for _, text := range []string{"", "\n\n", "# Nur ein Titel\n\nund Text\n", "Feff"} {
		vs, probleme := Parse(text)
		if len(vs) != 0 || len(probleme) != 0 {
			t.Errorf("%q: %d Versionen, Probleme %v", text, len(vs), probleme)
		}
		if p := Pruefe(vs); len(p) != 1 || !strings.Contains(p[0].Error(), "keine einzige Version") {
			t.Errorf("%q: Pruefe: %v", text, p)
		}
	}
}

func TestParseKaputteZeilen(t *testing.T) {
	for _, c := range []struct {
		name, text, problem  string
		versionen, eintraege int
	}{
		{"Überschrift ohne Datum", "## 1.0.0\n- Neu: a\n", "Überschrift", 0, 0},
		{"Datum ungültig", "## 1.0.0 – 2026-02-30\n- Neu: a\n", "Datum", 0, 0},
		{"Datum im falschen Format", "## 1.0.0 – 01.02.2026\n- Neu: a\n", "Datum", 0, 0},
		{"Nummer ungültig", "## v1.0 – 2026-02-03\n- Neu: a\n", "Versionsnummer", 0, 0},
		{"Nummer mit führender Null", "## 1.01.0 – 2026-02-03\n- Neu: a\n", "Versionsnummer", 0, 0},
		{"Zeile ohne Strich", "## 1.0.0 – 2026-02-03\nirgendein Satz\n- Neu: a\n", "erwartet", 1, 1},
		{"unbekannte Art", "## 1.0.0 – 2026-02-03\n- Behebt: a\n- Neu: b\n", "unbekannte Art", 1, 1},
		{"Strich ohne Art", "## 1.0.0 – 2026-02-03\n- einfach so\n- Neu: b\n", "erwartet", 1, 1},
		{"leerer Eintrag", "## 1.0.0 – 2026-02-03\n- Neu:\n- Neu:    \n- Besser: b\n", "leerer Eintrag", 1, 1},
		{"Eintrag ohne Version", "## kaputt\n- Neu: a\ntext\n", "keiner gültigen Version", 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			vs, probleme := Parse(c.text)
			if len(probleme) == 0 {
				t.Fatalf("kein Problem gemeldet; Versionen %+v", vs)
			}
			if !strings.Contains(probleme[0].Error(), c.problem) && !strings.Contains(probleme[len(probleme)-1].Error(), c.problem) {
				t.Errorf("Probleme %v nennen %q nicht", probleme, c.problem)
			}
			if len(vs) != c.versionen {
				t.Errorf("%d Versionen, want %d: %+v", len(vs), c.versionen, vs)
			}
			n := 0
			for _, v := range vs {
				n += len(v.Eintraege)
			}
			if n != c.eintraege {
				t.Errorf("%d Einträge, want %d", n, c.eintraege)
			}
		})
	}
}

func TestParseProblemMitZeilennummer(t *testing.T) {
	_, probleme := Parse("# T\n\n## 1.0.0 – 2026-02-03\n- Neu: a\n- Quatsch\n")
	if len(probleme) != 1 || !strings.HasPrefix(probleme[0].Error(), "Zeile 5:") {
		t.Fatalf("Probleme: %v", probleme)
	}
}

func TestParseDoppelteVersion(t *testing.T) {
	vs, probleme := Parse("## 1.0.0 – 2026-02-03\n- Neu: a\n## 1.0.0 – 2026-02-02\n- Neu: b\n")
	if len(probleme) != 1 || !strings.Contains(probleme[0].Error(), "zweimal") {
		t.Fatalf("Probleme: %v", probleme)
	}
	// Die erste bleibt unverändert; die Einträge der zweiten gehen nicht an
	// die erste.
	if len(vs) != 1 || len(vs[0].Eintraege) != 1 || vs[0].Eintraege[0].Text != "a" {
		t.Errorf("Versionen: %+v", vs)
	}
}

func TestPruefeReihenfolgeUndLeere(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	e := []Eintrag{{Neu, "a"}}
	for _, c := range []struct {
		name string
		vs   []Version
		want string
	}{
		{"aufsteigend", []Version{{"1.0.0", d("2026-01-02"), e}, {"1.0.1", d("2026-01-01"), e}}, "streng absteigen"},
		{"gleiche Nummer", []Version{{"1.0.0", d("2026-01-02"), e}, {"1.0.0", d("2026-01-01"), e}}, "streng absteigen"},
		{"Datum rückwärts", []Version{{"1.0.1", d("2026-01-01"), e}, {"1.0.0", d("2026-01-02"), e}}, "jünger"},
		{"zehn nach neun", []Version{{"1.0.9", d("2026-01-02"), e}, {"1.0.10", d("2026-01-01"), e}}, "streng absteigen"},
		{"ohne Eintrag", []Version{{"1.0.0", d("2026-01-02"), nil}}, "keinen Eintrag"},
		{"leerer Text", []Version{{"1.0.0", d("2026-01-02"), []Eintrag{{Neu, "  "}}}}, "leerer Eintrag"},
	} {
		p := Pruefe(c.vs)
		if len(p) == 0 || !strings.Contains(p[0].Error(), c.want) {
			t.Errorf("%s: Pruefe = %v, want %q", c.name, p, c.want)
		}
	}
	// Gleiches Datum bei absteigender Nummer ist in Ordnung (zwei Releases an einem Tag).
	if p := Pruefe([]Version{{"1.0.1", d("2026-01-01"), e}, {"1.0.0", d("2026-01-01"), e}}); len(p) != 0 {
		t.Errorf("zwei Releases am selben Tag: %v", p)
	}
	// Zehn nach neun: 1.0.10 über 1.0.9 ist richtig absteigend.
	if p := Pruefe([]Version{{"1.0.10", d("2026-01-02"), e}, {"1.0.9", d("2026-01-01"), e}}); len(p) != 0 {
		t.Errorf("1.0.10 über 1.0.9: %v", p)
	}
}

func TestPruefeVerboteneMuster(t *testing.T) {
	for _, text := range []string{
		"Läuft auf 203.0.113.9",
		"Adresse 10.0.0.1 nutzen",
		"Der mini hostet",
		"Per SSH auf den Server",
		"ssh root@host",
		"Siehe koordinator.yaml",
		"Siehe manifest.yml",
		"Schreibe an name@example.org",
		"Mehr unter https://example.org",
		"Datei internal/starter/app/app.go geändert",
		"app.go angepasst",
		"Siehe docs/" + "STAND" + ".md",
		"nach " + "STAND" + ".md eintragen",
		"Plan in superpowers",
		"token: abc",
		"Passwort=geheim",
		"Claude hat es gebaut",
		"Ein Agent hat es gebaut",
	} {
		e := []Eintrag{{Neu, text}}
		if p := Pruefe([]Version{{"1.0.0", time.Now(), e}}); len(p) == 0 {
			t.Errorf("%q wurde nicht beanstandet", text)
		}
	}
	for _, text := range []string{
		"Der Reiter „Karte“ zeigt die Welt von oben.",
		"Version 0.1.11 ist da, 5 Minuten, 100 Mbit, 14 GB.",
		"Geheimnisse und Benutzerpfade sind entfernt.",
		"Das Zip enthält die Anleitung als README.md.",
		"Minimal und Terminal sind keine Hostnamen.",
		"Der Tunnel startet nicht (Token fehlt nicht).",
	} {
		e := []Eintrag{{Neu, text}}
		if p := Pruefe([]Version{{"1.0.0", time.Now(), e}}); len(p) != 0 {
			t.Errorf("%q fälschlich beanstandet: %v", text, p)
		}
	}
}

func TestNummer(t *testing.T) {
	for s, ok := range map[string]bool{"0.1.11": true, "1.2.3": true, "10.20.30": true, "dev": false, "": false,
		"1.2": false, "1.2.3.4": false, "v1.2.3": false, "1.2.3-dirty": false, "1.2.3 ": false, "5963b1b": false, "01.2.3": false} {
		if _, got := ParseNummer(s); got != ok {
			t.Errorf("ParseNummer(%q) ok=%v, want %v", s, got, ok)
		}
	}
	a, _ := ParseNummer("0.1.9")
	b, _ := ParseNummer("0.1.10")
	if a.Vergleiche(b) != -1 || b.Vergleiche(a) != 1 || a.Vergleiche(a) != 0 {
		t.Error("Vergleiche: 0.1.9 < 0.1.10")
	}
}
