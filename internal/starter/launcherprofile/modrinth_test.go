package launcherprofile

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// Schema wie in den Migrationen von modrinth/code v0.23.6 (nur die benötigten
// Spalten der Tabellen, Namen und Verknüpfung unverändert).
const modrinthSchema = `
CREATE TABLE settings (id INTEGER NOT NULL CHECK (id = 0), custom_dir TEXT NULL, PRIMARY KEY (id));
CREATE TABLE instances (
	id TEXT NOT NULL, path TEXT NOT NULL, applied_content_set_id TEXT NULL,
	install_stage TEXT NOT NULL, name TEXT NOT NULL, PRIMARY KEY (id), UNIQUE (path));
CREATE TABLE instance_content_sets (
	id TEXT NOT NULL, instance_id TEXT NOT NULL, name TEXT NOT NULL,
	game_version TEXT NOT NULL, loader TEXT NOT NULL, loader_version TEXT NULL, PRIMARY KEY (id));
CREATE TABLE instance_quarantines (instance_id TEXT PRIMARY KEY NOT NULL);
INSERT INTO settings (id, custom_dir) VALUES (0, NULL);
`

// instanz fügt Instanz und Inhaltsset ein.
const modrinthInstanz = `
INSERT INTO instances (id, path, applied_content_set_id, install_stage, name) VALUES (?, ?, ?, ?, ?);
`

type mrInstanz struct {
	id, pfad, name, stufe, version, loader string
	ohneSet                                bool
}

func modrinthDB_(t *testing.T, ordner, schema string, instanzen []mrInstanz, nachher ...string) {
	t.Helper()
	if err := os.MkdirAll(ordner, 0o755); err != nil {
		t.Fatal(err)
	}
	db := mrOeffnen(t, ordner)
	defer db.Close()
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	for _, in := range instanzen {
		set := "set-" + in.id
		if in.ohneSet {
			set = ""
		}
		var setArg any = set
		if set == "" {
			setArg = nil
		}
		if _, err := db.Exec(modrinthInstanz, in.id, in.pfad, setArg, in.stufe, in.name); err != nil {
			t.Fatal(err)
		}
		if !in.ohneSet {
			if _, err := db.Exec(`INSERT INTO instance_content_sets (id, instance_id, name, game_version, loader) VALUES (?, ?, 'Default', ?, ?)`,
				set, in.id, in.version, in.loader); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, s := range nachher {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
}

// mrOeffnen öffnet (und legt an) app.db im Ordner, im Journalmodus DELETE.
func mrOeffnen(t *testing.T, ordner string) *sql.DB {
	t.Helper()
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(filepath.Join(ordner, "app.db")), "/")}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	return db
}

func standardInstanzen() []mrInstanz {
	return []mrInstanz{
		{id: "i-fabric", pfad: "Wanderwelt 26.2", name: "Wanderwelt", stufe: "installed", version: "26.2", loader: "fabric"},
		{id: "i-vanilla", pfad: "Vanilla", name: "Vanilla pur", stufe: "installed", version: "26.2", loader: "vanilla"},
		{id: "i-alt", pfad: "Alt", name: "Alte Welt", stufe: "installed", version: "1.21.4", loader: "fabric"},
		{id: "i-neo", pfad: "Neo", name: "NeoForge", stufe: "installed", version: "26.2", loader: "neoforge"},
		{id: "i-halb", pfad: "Halb", name: "Halb installiert", stufe: "minecraft_installing", version: "26.2", loader: "fabric"},
		{id: "i-ohneset", pfad: "OhneSet", name: "Ohne Inhaltsset", stufe: "installed", ohneSet: true},
		{id: "i-trick", pfad: filepath.Join("..", "..", "Windows"), name: "Pfadtrick", stufe: "installed", version: "26.2", loader: "fabric"},
	}
}

func TestModrinthProfile(t *testing.T) {
	o := testOpts(t)
	modrinthDB_(t, o.ModrinthDir0(), modrinthSchema, standardInstanzen(),
		`INSERT INTO instance_quarantines (instance_id) VALUES ('i-neo')`)
	e := Erkennen(o)[1]

	if !e.Gefunden {
		t.Fatalf("nicht gefunden: %+v", e)
	}
	if len(e.Profile) != 6 {
		t.Fatalf("%d Profile: %+v", len(e.Profile), e.Profile)
	}
	if !strings.Contains(e.Hinweis, "1 Instanz mit ungültigem Ordnernamen übergangen") {
		t.Errorf("Hinweis = %q", e.Hinweis)
	}
	profileDir := filepath.Join(o.ModrinthDir0(), "profiles")

	p := profilMit(t, e, "i-fabric")
	erwarte(t, p, true, "")
	if p.Name != "Wanderwelt" || p.MCVersion != "26.2" || p.Loader != LoaderFabric || p.Geteilt || p.Launcher != Modrinth ||
		p.ModsOrdner != filepath.Join(profileDir, "Wanderwelt 26.2", "mods") || p.Hinweis != "" {
		t.Errorf("i-fabric: %+v", p)
	}
	erwarte(t, profilMit(t, e, "i-vanilla"), false, "Loader: Vanilla")
	erwarte(t, profilMit(t, e, "i-alt"), false, "Minecraft 1.21.4 statt 26.2")
	// Quarantäne zählt als nicht kompatibel, auch wenn Loader und Version stimmen würden.
	erwarte(t, profilMit(t, e, "i-neo"), false, "Loader: NeoForge, in der Modrinth App unter Quarantäne")

	p = profilMit(t, e, "i-halb")
	erwarte(t, p, true, "")
	if !strings.Contains(p.Hinweis, "nicht abgeschlossen") {
		t.Errorf("i-halb: %+v", p)
	}
	// Instanz ohne verknüpftes Inhaltsset: unbekannt, kein Panic.
	erwarte(t, profilMit(t, e, "i-ohneset"), false, "Loader unbekannt, Version unbekannt")
}

// Der Datenordner kann in den Einstellungen verschoben sein.
func TestModrinthCustomDir(t *testing.T) {
	o := testOpts(t)
	modrinthDB_(t, o.ModrinthDir0(), modrinthSchema, standardInstanzen()[:1],
		`UPDATE settings SET custom_dir = 'D:\Spiele\Modrinth Daten' WHERE id = 0`)
	p := profilMit(t, Erkennen(o)[1], "i-fabric")
	if p.ModsOrdner != filepath.Join(`D:\Spiele\Modrinth Daten`, "profiles", "Wanderwelt 26.2", "mods") {
		t.Errorf("ModsOrdner = %q", p.ModsOrdner)
	}

	// Leerer Wert: Standard.
	o = testOpts(t)
	modrinthDB_(t, o.ModrinthDir0(), modrinthSchema, standardInstanzen()[:1],
		`UPDATE settings SET custom_dir = '  ' WHERE id = 0`)
	p = profilMit(t, Erkennen(o)[1], "i-fabric")
	if p.ModsOrdner != filepath.Join(o.ModrinthDir0(), "profiles", "Wanderwelt 26.2", "mods") {
		t.Errorf("ModsOrdner = %q", p.ModsOrdner)
	}

	// Keine Einstellungen lesbar: Standard mit Hinweis.
	o = testOpts(t)
	ohneSettings := strings.NewReplacer(
		"CREATE TABLE settings (id INTEGER NOT NULL CHECK (id = 0), custom_dir TEXT NULL, PRIMARY KEY (id));", "",
		"INSERT INTO settings (id, custom_dir) VALUES (0, NULL);", "").Replace(modrinthSchema)
	modrinthDB_(t, o.ModrinthDir0(), ohneSettings, standardInstanzen()[:1])
	e := Erkennen(o)[1]
	if !strings.Contains(e.Hinweis, "Standardordner angenommen") || len(e.Profile) != 1 {
		t.Errorf("ohne settings: %+v", e)
	}
}

// Ältere App-Versionen: Tabelle profiles.
func TestModrinthAltesSchema(t *testing.T) {
	o := testOpts(t)
	modrinthDB_(t, o.ModrinthDir0(), `
CREATE TABLE profiles (path TEXT NOT NULL, install_stage TEXT NOT NULL, name TEXT NOT NULL,
	game_version TEXT NOT NULL, mod_loader TEXT NOT NULL, PRIMARY KEY (path));
INSERT INTO profiles VALUES ('Alt Fabric', 'installed', 'Alt Fabric', '26.2', 'fabric');
INSERT INTO profiles VALUES ('Alt Vanilla', 'installed', 'Alt Vanilla', '1.21', 'vanilla');
`, nil)
	e := Erkennen(o)[1]
	if len(e.Profile) != 2 {
		t.Fatalf("%+v", e)
	}
	erwarte(t, profilMit(t, e, "Alt Fabric"), true, "")
	erwarte(t, profilMit(t, e, "Alt Vanilla"), false, "Loader: Vanilla, Minecraft 1.21 statt 26.2")
}

// Mit nicht leerer WAL-Datei (App läuft): Die neuesten Instanzen stehen nur
// dort; gelesen wird eine Kopie, die danach verschwindet. Original unverändert.
func TestModrinthMitWAL(t *testing.T) {
	o := testOpts(t)
	ordner := o.ModrinthDir0()
	modrinthDB_(t, ordner, modrinthSchema, standardInstanzen()[:1])

	// App-Verbindung im WAL-Modus, ohne Checkpoint, bleibt offen.
	app := mrOeffnen(t, ordner)
	defer app.Close()
	for _, s := range []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA wal_autocheckpoint = 0`,
		`INSERT INTO instances (id, path, applied_content_set_id, install_stage, name) VALUES ('i-neu', 'Neu', 'set-neu', 'installed', 'Frisch aus der WAL')`,
		`INSERT INTO instance_content_sets (id, instance_id, name, game_version, loader) VALUES ('set-neu', 'i-neu', 'Default', '26.2', 'fabric')`,
	} {
		if _, err := app.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	wal := filepath.Join(ordner, "app.db-wal")
	if fi, err := os.Stat(wal); err != nil || fi.Size() == 0 {
		t.Fatalf("Testaufbau: WAL-Datei fehlt oder leer: %v", err)
	}
	dbVorher, _ := os.ReadFile(filepath.Join(ordner, "app.db"))
	walVorher, _ := os.ReadFile(wal)

	e := Erkennen(o)[1]
	erwarte(t, profilMit(t, e, "i-neu"), true, "")
	profilMit(t, e, "i-fabric")

	// Kopie entfernt.
	if rest, _ := filepath.Glob(filepath.Join(o.TempDir, "wanderwelt-modrinth-*")); len(rest) != 0 {
		t.Errorf("Kopie nicht entfernt: %v", rest)
	}
	// Original unverändert (nicht gecheckpointet, nichts geschrieben).
	dbNachher, _ := os.ReadFile(filepath.Join(ordner, "app.db"))
	walNachher, _ := os.ReadFile(wal)
	if string(dbVorher) != string(dbNachher) || string(walVorher) != string(walNachher) {
		t.Errorf("app.db/app.db-wal wurden verändert")
	}
}

// Ohne WAL wird nicht kopiert; die DB wird nur gelesen (Datei schreibgeschützt).
func TestModrinthOhneWALSchreibgeschuetzt(t *testing.T) {
	o := testOpts(t)
	ordner := o.ModrinthDir0()
	modrinthDB_(t, ordner, modrinthSchema, standardInstanzen()[:1])
	db := filepath.Join(ordner, "app.db")
	if err := os.Chmod(db, 0o444); err != nil {
		t.Fatal(err)
	}
	vorher, _ := os.ReadFile(db)
	// TempDir zeigt auf ein nicht vorhandenes Verzeichnis: Eine Kopie wäre ein Fehler.
	o.TempDir = filepath.Join(o.TempDir, "gibt-es-nicht")
	e := Erkennen(o)[1]
	if len(e.Profile) != 1 || e.Hinweis != "" {
		t.Fatalf("%+v", e)
	}
	nachher, _ := os.ReadFile(db)
	if string(vorher) != string(nachher) {
		t.Errorf("app.db wurde verändert")
	}
	if rest, _ := filepath.Glob(filepath.Join(ordner, "app.db-*")); len(rest) != 0 {
		t.Errorf("Hilfsdateien neben app.db: %v", rest)
	}
}

func TestModrinthKaputtUndFehlend(t *testing.T) {
	o := testOpts(t)
	e := Erkennen(o)[1]
	if e.Gefunden || e.Hinweis != "Modrinth App nicht gefunden" {
		t.Errorf("fehlt: %+v", e)
	}

	// Ordner ohne app.db.
	if err := os.MkdirAll(o.ModrinthDir0(), 0o755); err != nil {
		t.Fatal(err)
	}
	if e := Erkennen(o)[1]; e.Gefunden {
		t.Errorf("Ordner ohne app.db: %+v", e)
	}

	db := filepath.Join(o.ModrinthDir0(), "app.db")
	for name, inhalt := range map[string]string{
		"leer":  "",
		"muell": strings.Repeat("kein sqlite ", 200),
	} {
		schreibe(t, db, inhalt)
		e := Erkennen(o)[1]
		if name == "leer" {
			// Eine leere Datei ist für SQLite eine gültige, leere Datenbank.
			if !e.Gefunden || len(e.Profile) != 0 || e.Hinweis == "" {
				t.Errorf("%s: %+v", name, e)
			}
			continue
		}
		if !e.Gefunden || len(e.Profile) != 0 || e.Hinweis != "app.db nicht lesbar" {
			t.Errorf("%s: %+v", name, e)
		}
	}
	if err := os.Remove(db); err != nil {
		t.Fatal(err)
	}

	// Gültige Datenbank ohne Instanztabellen.
	modrinthDB_(t, o.ModrinthDir0(), `CREATE TABLE settings (id INTEGER, custom_dir TEXT);`, nil)
	e = Erkennen(o)[1]
	if !e.Gefunden || len(e.Profile) != 0 || !strings.Contains(e.Hinweis, "unbekanntes Schema") {
		t.Errorf("ohne Instanztabelle: %+v", e)
	}
	if rest, _ := filepath.Glob(filepath.Join(o.TempDir, "wanderwelt-modrinth-*")); len(rest) != 0 {
		t.Errorf("Kopie nicht entfernt: %v", rest)
	}
}

// THESEUS_CONFIG_DIR gilt nur, wenn AppData nicht eingesetzt ist.
func TestModrinthThesesConfigDir(t *testing.T) {
	o := testOpts(t)
	o.AppData = ""
	o.ModrinthDir = ""
	t.Setenv("APPDATA", filepath.Join(t.TempDir(), "leer"))
	eigen := filepath.Join(t.TempDir(), "Eigener Ordner")
	modrinthDB_(t, eigen, modrinthSchema, standardInstanzen()[:1])
	t.Setenv("THESEUS_CONFIG_DIR", eigen)
	e := Erkennen(o)[1]
	if !e.Gefunden || len(e.Profile) != 1 {
		t.Errorf("THESEUS_CONFIG_DIR: %+v", e)
	}
}

// ModrinthDir0 ist der Einstellungsordner der Testumgebung.
func (o Opts) ModrinthDir0() string {
	return filepath.Join(o.AppData, "ModrinthApp")
}
