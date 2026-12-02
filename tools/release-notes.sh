#!/bin/sh
# Schreibt den Text des GitHub-Releases aus dem Changelog des Starters:
# den Abschnitt „## <Version> – <Datum>“ aus internal/starter/changelog/CHANGELOG.md,
# ohne die Überschrift, die Zeilen „- Neu: …“ als „- **Neu:** …“. Fehlt die
# Version, scheitert das Release (derselbe Fehler, den der Test beim Taggen meldet).
#   tools/release-notes.sh <Version ohne v> [Ausgabedatei]   (Standard: bin/release/notes.md)
# Läuft im Release-Workflow vor GoReleaser; lokal aus Git Bash aufrufen (sh und awk).
set -e
ver=${1:?Version ohne v, z. B. 0.1.12}
aus=${2:-bin/release/notes.md}
quelle=internal/starter/changelog/CHANGELOG.md
mkdir -p "$(dirname "$aus")"
awk -v v="$ver" '
  /^## / { if (drin) exit; if (index($0, "## " v " ") == 1) drin = gefunden = 1; next }
  drin && NF {
    if (match($0, /^- (Neu|Besser|Behoben): /)) {
      art = substr($0, 3, RLENGTH - 4)
      print "- **" art ":** " substr($0, RLENGTH + 1)
    } else print
  }
  END { if (!gefunden) exit 1 }
' "$quelle" > "$aus" || { echo "Changelog hat keinen Abschnitt für Version $ver" >&2; rm -f "$aus"; exit 1; }
[ -s "$aus" ] || { echo "Abschnitt für Version $ver ist leer" >&2; rm -f "$aus"; exit 1; }
