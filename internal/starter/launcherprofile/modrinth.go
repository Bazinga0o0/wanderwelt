package launcherprofile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite" // reines Go, kein CGO
)

// Modrinth App (Quellcode v0.23.6, packages/app-lib):
//   - Einstellungsordner (app.db): THESEUS_CONFIG_DIR, sonst %APPDATA%\ModrinthApp.
//   - Datenordner config_dir = settings.custom_dir (falls gesetzt), sonst der
//     Einstellungsordner; Instanzen liegen in <config_dir>\profiles\<path>.
//   - instances.applied_content_set_id verweist auf instance_content_sets.id
//     (game_version, loader). Ältere Versionen haben stattdessen die Tabelle
//     profiles (path, name, install_stage, game_version, mod_loader).

const (
	modrinthDB    = "app.db"
	maxDBKopie    = 1 << 30 // größere app.db nicht kopieren
	abfrageFrist  = 20 * time.Second
	instanzenName = "profiles"
)

func erkenneModrinth(o Opts) Erkannt {
	e := Erkannt{Launcher: Modrinth}
	dbPfad := filepath.Join(o.ModrinthDir, modrinthDB)
	if !istDatei(dbPfad) {
		e.Hinweis = "Modrinth App nicht gefunden"
		return e
	}
	e.Gefunden = true

	db, aufraeumen, err := oeffneNurLesend(dbPfad, o.TempDir)
	if err != nil {
		e.Hinweis = modrinthDBHinweis(err)
		return e
	}
	defer aufraeumen()

	ctx, cancel := context.WithTimeout(context.Background(), abfrageFrist)
	defer cancel()

	var hinweise []string
	datenordner := o.ModrinthDir
	var custom sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT custom_dir FROM settings WHERE id = 0`).Scan(&custom); err != nil {
		hinweise = append(hinweise, "Datenordner der Modrinth App nicht ermittelbar, Standardordner angenommen")
	} else if strings.TrimSpace(custom.String) != "" {
		datenordner = custom.String
	}

	zeilen, err := modrinthInstanzen(ctx, db)
	if err != nil {
		e.Hinweis = verbinde(append(hinweise, modrinthDBHinweis(err))...)
		return e
	}
	quarantaene := modrinthQuarantaene(ctx, db)

	unsicher := 0
	for _, z := range zeilen {
		if !filepath.IsLocal(z.pfad) {
			unsicher++
			continue
		}
		p := Profil{
			Launcher:   Modrinth,
			ID:         z.id,
			Name:       z.name,
			MCVersion:  strings.TrimSpace(z.version),
			Loader:     normLoader(z.loader),
			ModsOrdner: filepath.Join(datenordner, instanzenName, z.pfad, "mods"),
		}
		if p.Name == "" {
			p.Name = z.pfad
		}
		p.setzeKompat("", o.Zielversion)
		if z.stufe != "" && z.stufe != "installed" {
			p.Hinweis = "Installation in der Modrinth App nicht abgeschlossen (" + z.stufe + ")"
		}
		if quarantaene[z.id] {
			p.Kompatibel = false
			if p.Grund == "" {
				p.Grund = "in der Modrinth App unter Quarantäne"
			} else {
				p.Grund += ", in der Modrinth App unter Quarantäne"
			}
		}
		e.Profile = append(e.Profile, p)
	}
	if unsicher > 0 {
		hinweise = append(hinweise, plural(unsicher, "Instanz", "Instanzen")+" mit ungültigem Ordnernamen übergangen")
	}
	sort.Slice(e.Profile, func(a, b int) bool { return profilKleiner(e.Profile[a], e.Profile[b]) })
	e.Hinweis = verbinde(hinweise...)
	return e
}

type modrinthZeile struct {
	id, pfad, name, stufe, version, loader string
}

// modrinthInstanzen liest die Instanzen: neues Schema (instances +
// instance_content_sets) oder, bei älteren Versionen, die Tabelle profiles.
func modrinthInstanzen(ctx context.Context, db *sql.DB) ([]modrinthZeile, error) {
	hat := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name IN ('instances', 'profiles')`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		hat[n] = true
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	var q string
	switch {
	case hat["instances"]:
		q = `SELECT i.id, i.path, i.name, i.install_stage,
			COALESCE(c.game_version, ''), COALESCE(c.loader, '')
			FROM instances i
			LEFT JOIN instance_content_sets c
			  ON c.id = i.applied_content_set_id AND c.instance_id = i.id`
	case hat["profiles"]:
		q = `SELECT path, path, name, install_stage,
			COALESCE(game_version, ''), COALESCE(mod_loader, '')
			FROM profiles`
	default:
		return nil, errKeinSchema
	}
	rows, err = db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []modrinthZeile
	for rows.Next() {
		var z modrinthZeile
		var name, stufe sql.NullString
		if err := rows.Scan(&z.id, &z.pfad, &name, &stufe, &z.version, &z.loader); err != nil {
			return nil, err
		}
		z.name, z.stufe = name.String, stufe.String
		out = append(out, z)
	}
	return out, rows.Err()
}

var errKeinSchema = errors.New("keine Instanztabelle")

// modrinthQuarantaene liefert die IDs der Instanzen unter Quarantäne; fehlt
// die Tabelle (ältere App), ist die Menge leer.
func modrinthQuarantaene(ctx context.Context, db *sql.DB) map[string]bool {
	out := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT instance_id FROM instance_quarantines`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

func modrinthDBHinweis(err error) string {
	if errors.Is(err, errKeinSchema) {
		return modrinthDB + ": keine Instanzen gefunden (unbekanntes Schema)"
	}
	return modrinthDB + " nicht lesbar"
}

// oeffneNurLesend öffnet app.db so, dass die laufende Modrinth App nicht
// gestört wird und nichts geschrieben wird.
//
//   - Ohne (oder mit leerer) WAL-Datei: direkt, schreibgeschützt und
//     "immutable" (keine Sperren, keine Journal-Dateien).
//   - Mit nicht leerer WAL-Datei (App läuft oder wurde nicht sauber beendet):
//     "immutable" würde die WAL ignorieren und neueste Instanzen übersehen.
//     Darum entsteht eine Kopie von app.db und app.db-wal in einem
//     temporären Ordner, die der Aufruf nach dem Lesen wieder entfernt.
func oeffneNurLesend(dbPfad, tempDir string) (*sql.DB, func(), error) {
	keine := func() {}
	if fi, err := os.Stat(dbPfad + "-wal"); err == nil && fi.Size() > 0 {
		kopie, aufraeumen, err := kopiereMitWAL(dbPfad, tempDir)
		if err != nil {
			return nil, keine, err
		}
		db, err := sqlOeffnen(kopie, "")
		if err != nil {
			aufraeumen()
			return nil, keine, err
		}
		return db, func() { db.Close(); aufraeumen() }, nil
	}
	db, err := sqlOeffnen(dbPfad, "mode=ro&immutable=1")
	if err != nil {
		return nil, keine, err
	}
	return db, func() { db.Close() }, nil
}

func kopiereMitWAL(dbPfad, tempDir string) (string, func(), error) {
	if fi, err := os.Stat(dbPfad); err != nil {
		return "", nil, err
	} else if fi.Size() > maxDBKopie {
		return "", nil, errors.New("app.db zu groß zum Kopieren")
	}
	dir, err := os.MkdirTemp(tempDir, "wanderwelt-modrinth-*")
	if err != nil {
		return "", nil, err
	}
	aufraeumen := func() { os.RemoveAll(dir) }
	kopie := filepath.Join(dir, modrinthDB)
	// Erst die WAL kopieren: Sie ist kleiner als die DB und ändert sich
	// schneller; die DB-Datei kommt danach und ist damit mindestens so neu.
	if err := kopiere(dbPfad+"-wal", kopie+"-wal"); err != nil {
		aufraeumen()
		return "", nil, err
	}
	if err := kopiere(dbPfad, kopie); err != nil {
		aufraeumen()
		return "", nil, err
	}
	return kopie, aufraeumen, nil
}

func kopiere(von, nach string) error {
	in, err := os.Open(von)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(nach, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// sqlOeffnen öffnet eine SQLite-Datei über eine file:-URI (Pfade mit Umlauten
// und Leerzeichen werden dabei maskiert) und prüft, dass sie sich lesen lässt.
func sqlOeffnen(pfad, abfrage string) (*sql.DB, error) {
	abs, err := filepath.Abs(pfad)
	if err != nil {
		return nil, err
	}
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/... -> /C:/...
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: abfrage}
	if abfrage != "" {
		u.RawQuery += "&"
	}
	u.RawQuery += "_pragma=query_only(1)&_pragma=busy_timeout(2000)"
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), abfrageFrist)
	defer cancel()
	// Ein erster Zugriff, damit ein kaputtes Format sofort auffällt.
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master`).Scan(&n); err != nil {
		db.Close()
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	return db, nil
}
