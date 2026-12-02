// Package changelog liest die Neuigkeiten-Datei des Starters (CHANGELOG.md,
// mit go:embed eingebettet): was sich über die Versionen getan hat, für das
// Fenster. Das Format ist ein kleines Markdown-Subset, das Menschen leicht
// pflegen und das sich ohne Abhängigkeit lesen lässt:
//
//	## 0.1.11 – 2026-12-01
//	- Neu: …
//	- Besser: …
//	- Behoben: …
//
// Was vor der ersten „## “-Überschrift steht, ist Vorspann und wird nicht
// gelesen. Der Starter nimmt zur Laufzeit, was sich lesen lässt (Parse liefert
// die guten Versionen und die Probleme getrennt); ein Test verlangt, dass es
// keine Probleme gibt (Pruefe).
package changelog

import (
	_ "embed"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed CHANGELOG.md
var quelle string

// Art eines Eintrags.
type Art int

const (
	Neu Art = iota
	Besser
	Behoben
)

// Arten in der Reihenfolge der Anzeige.
var Arten = []Art{Neu, Besser, Behoben}

// String ist das Wort vor dem Doppelpunkt („Neu“, „Besser“, „Behoben“).
func (a Art) String() string {
	switch a {
	case Neu:
		return "Neu"
	case Besser:
		return "Besser"
	case Behoben:
		return "Behoben"
	}
	return "?"
}

// Eintrag ist eine Zeile unter einer Version.
type Eintrag struct {
	Art  Art
	Text string
}

// Version ist ein Abschnitt der Datei.
type Version struct {
	Nummer    string // „0.1.11“
	Datum     time.Time
	Eintraege []Eintrag
}

var (
	kopfRe    = regexp.MustCompile(`^##\s+(\S+)\s+[–-]\s+(\S+)\s*$`)
	nummerRe  = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`)
	eintragRe = regexp.MustCompile(`^-\s+([^:\s]+):\s*(.*)$`)
)

// Parse liest text. Es liefert die Versionen in Dateireihenfolge und alle
// Probleme (mit Zeilennummer, ab 1). Eine Version mit kaputter Überschrift
// oder doppelter Nummer fällt samt ihren Einträgen weg; ein kaputter Eintrag
// fällt allein weg. Eine Version ohne gültigen Eintrag bleibt in der Liste
// (Pruefe meldet sie).
func Parse(text string) ([]Version, []error) {
	var (
		vs       []Version
		probleme []error
		aktuell  *Version // nil: kein gültiger Abschnitt offen
		inhalt   bool     // hinter der ersten Überschrift
		gesehen  = map[string]bool{}
	)
	schliesse := func() {
		if aktuell != nil {
			vs = append(vs, *aktuell)
			aktuell = nil
		}
	}
	melde := func(n int, format string, a ...any) {
		probleme = append(probleme, fmt.Errorf("Zeile %d: %s", n, fmt.Sprintf(format, a...)))
	}
	text = strings.TrimPrefix(text, "Feff")
	for i, zeile := range strings.Split(text, "\n") {
		n := i + 1
		zeile = strings.TrimRight(zeile, " \t\r")
		if strings.HasPrefix(zeile, "## ") {
			schliesse()
			inhalt = true
			m := kopfRe.FindStringSubmatch(zeile)
			if m == nil {
				melde(n, "Überschrift nicht im Format „## 0.1.0 – 2026-01-31“: %q", zeile)
				continue
			}
			if !nummerRe.MatchString(m[1]) {
				melde(n, "Versionsnummer %q ist nicht von der Form 1.2.3", m[1])
				continue
			}
			datum, err := time.Parse("2006-01-02", m[2])
			if err != nil {
				melde(n, "Datum %q der Version %s ist ungültig (JJJJ-MM-TT)", m[2], m[1])
				continue
			}
			if gesehen[m[1]] {
				melde(n, "Version %s steht zweimal in der Datei", m[1])
				continue
			}
			gesehen[m[1]] = true
			aktuell = &Version{Nummer: m[1], Datum: datum}
			continue
		}
		if !inhalt || zeile == "" {
			continue
		}
		if aktuell == nil {
			// Unter einer verworfenen Überschrift: nicht zusätzlich melden.
			if strings.HasPrefix(zeile, "- ") {
				continue
			}
			melde(n, "Zeile gehört zu keiner gültigen Version: %q", zeile)
			continue
		}
		m := eintragRe.FindStringSubmatch(zeile)
		if m == nil {
			melde(n, "erwartet „- Neu: …“, „- Besser: …“ oder „- Behoben: …“, steht aber %q", zeile)
			continue
		}
		var art Art
		switch m[1] {
		case "Neu":
			art = Neu
		case "Besser":
			art = Besser
		case "Behoben":
			art = Behoben
		default:
			melde(n, "unbekannte Art %q (erlaubt: Neu, Besser, Behoben)", m[1])
			continue
		}
		if strings.TrimSpace(m[2]) == "" {
			melde(n, "leerer Eintrag „%s:“", m[1])
			continue
		}
		aktuell.Eintraege = append(aktuell.Eintraege, Eintrag{Art: art, Text: strings.TrimSpace(m[2])})
	}
	schliesse()
	return vs, probleme
}

var (
	einmal    sync.Once
	eingebaut []Version
)

// Eingebaut liefert die Versionen der eingebetteten Datei (einmal gelesen,
// neueste zuerst, wie die Datei sie führt). Nicht verändern.
func Eingebaut() []Version {
	einmal.Do(func() { eingebaut, _ = Parse(quelle) })
	return eingebaut
}

// Quelle ist der Text der eingebetteten Datei (für Tests).
func Quelle() string { return quelle }

// Nummer ist eine Version „MAJOR.MINOR.PATCH“.
type Nummer [3]int

// ParseNummer liest „1.2.3“; ok ist false für alles andere (auch „dev“,
// Commit-Kurzformen und Zusätze wie „-dirty“).
func ParseNummer(s string) (n Nummer, ok bool) {
	m := nummerRe.FindStringSubmatch(s)
	if m == nil {
		return Nummer{}, false
	}
	for i := range 3 {
		v, err := strconv.Atoi(m[i+1])
		if err != nil {
			return Nummer{}, false
		}
		n[i] = v
	}
	return n, true
}

// Vergleiche liefert -1, 0 oder 1, je nachdem ob a älter, gleich oder neuer
// als b ist.
func (a Nummer) Vergleiche(b Nummer) int {
	for i := range 3 {
		switch {
		case a[i] < b[i]:
			return -1
		case a[i] > b[i]:
			return 1
		}
	}
	return 0
}
