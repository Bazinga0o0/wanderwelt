package changelog

import (
	"fmt"
	"regexp"
	"strings"
)

// verboten sind Muster, die in einem Eintrag nichts verloren haben: Die Datei
// geht ins öffentliche Repo und in jede exe. Keine Hostnamen oder Adressen
// von Servern, keine Zugänge, keine Dateinamen und Verweise auf interne
// Unterlagen, keine E-Mail-Adressen, keine Namen der Werkzeuge im Hintergrund.
var verboten = []struct {
	name string
	re   *regexp.Regexp
}{
	{"IP-Adresse", regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`)},
	{"E-Mail-Adresse", regexp.MustCompile(`[^\s@]+@[^\s@]+\.[A-Za-z]{2,}`)},
	{"Webadresse", regexp.MustCompile(`(?i)https?://|www\.`)},
	{"Hostname „mini“", regexp.MustCompile(`(?i)\bmini\b`)},
	{"ssh", regexp.MustCompile(`(?i)\bssh\b`)},
	{"YAML-Datei", regexp.MustCompile(`(?i)\.ya?ml\b`)},
	{"Go-Datei oder Paketpfad", regexp.MustCompile(`(?i)\.go\b|\binternal/|\bcmd/`)},
	{"Verweis auf interne Unterlagen", regexp.MustCompile(`(?i)STAND\.md|superpowers|\bdocs/`)},
	{"Token oder Passwort", regexp.MustCompile(`(?i)\b(token|passwort|password|secret|geheimnis)\w*\s*[:=]`)},
	{"Werkzeug im Hintergrund", regexp.MustCompile(`(?i)\bclaude\b|\bagent\b|\bsubagent`)},
}

// Pruefe prüft die Regeln, die Parse nicht prüft: mindestens eine Version,
// Nummern streng absteigend, Daten nicht aufsteigend, jede Version mit
// mindestens einem Eintrag, keine verbotenen Muster. Parse-Probleme gehören
// dem Aufrufer.
func Pruefe(vs []Version) []error {
	var fehler []error
	f := func(format string, a ...any) { fehler = append(fehler, fmt.Errorf(format, a...)) }
	if len(vs) == 0 {
		f("keine einzige Version in der Datei")
	}
	for i, v := range vs {
		n, ok := ParseNummer(v.Nummer)
		if !ok {
			f("Version %q ist keine Nummer der Form 1.2.3", v.Nummer)
			continue
		}
		if len(v.Eintraege) == 0 {
			f("Version %s hat keinen Eintrag", v.Nummer)
		}
		if i > 0 {
			if vor, ok := ParseNummer(vs[i-1].Nummer); ok && vor.Vergleiche(n) <= 0 {
				f("Version %s steht unter %s; die Versionen müssen streng absteigen (neueste oben)", v.Nummer, vs[i-1].Nummer)
			}
			if v.Datum.After(vs[i-1].Datum) {
				f("Version %s (%s) ist jünger als %s (%s), steht aber darunter", v.Nummer, v.Datum.Format("2006-01-02"), vs[i-1].Nummer, vs[i-1].Datum.Format("2006-01-02"))
			}
		}
		for _, e := range v.Eintraege {
			if strings.TrimSpace(e.Text) == "" {
				f("Version %s: leerer Eintrag", v.Nummer)
			}
			for _, vb := range verboten {
				if vb.re.MatchString(e.Text) {
					f("Version %s: %s in %q", v.Nummer, vb.name, e.Text)
				}
			}
		}
	}
	return fehler
}

// Enthaelt: Kennt die Liste diese Version?
func Enthaelt(vs []Version, nummer string) bool {
	for _, v := range vs {
		if v.Nummer == nummer {
			return true
		}
	}
	return false
}
