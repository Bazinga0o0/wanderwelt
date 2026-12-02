package deps

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fabricAttrappe ist ein HTTPS-Metadienst (httptest, nie das echte Netz).
type fabricAttrappe struct {
	srv *httptest.Server
	mu  sync.Mutex
	// anfragen: Pfade der Anfragen in der Reihenfolge.
	anfragen []string
	// liste: Antwort auf /v2/versions/loader/<mc>; profil: auf .../profile/json.
	liste  func(w http.ResponseWriter, r *http.Request)
	profil func(w http.ResponseWriter, r *http.Request, loader string)
}

func neueFabricAttrappe(t *testing.T) *fabricAttrappe {
	t.Helper()
	a := &fabricAttrappe{}
	a.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.anfragen = append(a.anfragen, r.URL.Path)
		a.mu.Unlock()
		teile := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		// v2/versions/loader/<mc>[/<loader>/profile/json]
		switch {
		case len(teile) == 4 && teile[0] == "v2" && teile[1] == "versions" && teile[2] == "loader":
			a.liste(w, r)
		case len(teile) == 7 && teile[5] == "profile" && teile[6] == "json":
			a.profil(w, r, teile[4])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(a.srv.Close)
	return a
}

func (a *fabricAttrappe) gesehen() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.anfragen...)
}

// listeMit antwortet mit diesen Loader-Versionen (stabil: "+" vor der Version
// unbeachtet, "!" davor heißt instabil).
func listeMit(vs ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		type e struct {
			Loader struct {
				Version string `json:"version"`
				Stable  bool   `json:"stable"`
			} `json:"loader"`
		}
		var out []e
		for _, v := range vs {
			var x e
			x.Loader.Stable = !strings.HasPrefix(v, "!")
			x.Loader.Version = strings.TrimPrefix(v, "!")
			out = append(out, x)
		}
		json.NewEncoder(w).Encode(out)
	}
}

// profilJSON ist ein gültiges Launcher-Profil.
func profilJSON(id, mc string) string {
	return `{"id":"` + id + `","inheritsFrom":"` + mc + `","type":"release","mainClass":"net.fabricmc.loader.impl.launch.knot.KnotClient",` +
		`"arguments":{"game":[],"jvm":["-DFabricMcEmu= net.minecraft.client.main.Main "]},"libraries":[{"name":"net.fabricmc:fabric-loader:0.20.1","url":"https://maven.fabricmc.net/"}]}`
}

func profilMit(mc string) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, _ *http.Request, loader string) {
		w.Write([]byte(profilJSON("fabric-loader-"+loader+"-"+mc, mc)))
	}
}

// versuch installiert gegen die Attrappe in einen frischen .minecraft-Ordner.
func (a *fabricAttrappe) versuch(t *testing.T, mc string) (mcDir string, res FabricInstalliert, err error) {
	t.Helper()
	mcDir = t.TempDir()
	res, err = installFabric(t.Context(), a.srv.Client(), a.srv.URL, mcDir, mc)
	return
}

func dateienUnter(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

// Gültiger Ablauf: die neueste STABILE Loader-Version (nicht die neueste
// überhaupt), Datei an der erwarteten Stelle mit dem Inhalt des Dienstes, kein
// Rest einer temporären Datei, sonst nichts geschrieben.
func TestInstallFabricGueltig(t *testing.T) {
	a := neueFabricAttrappe(t)
	a.liste = listeMit("!0.21.0-beta.1", "0.20.1", "0.19.9", "!0.22.0")
	a.profil = profilMit("26.2")
	mcDir, res, err := a.versuch(t, "26.2")
	if err != nil {
		t.Fatal(err)
	}
	id := "fabric-loader-0.20.1-26.2"
	if res.ID != id || res.Loader != "0.20.1" || !res.Neu {
		t.Fatalf("Ergebnis %+v", res)
	}
	want := filepath.Join(mcDir, "versions", id, id+".json")
	if res.Datei != want {
		t.Errorf("Datei %s, erwartet %s", res.Datei, want)
	}
	got, err := os.ReadFile(want)
	if err != nil || string(got) != profilJSON(id, "26.2") {
		t.Fatalf("Inhalt %q, Fehler %v", got, err)
	}
	if fs := dateienUnter(t, mcDir); len(fs) != 1 {
		t.Errorf("Dateien: %v, erwartet nur die Profil-JSON", fs)
	}
	if g := a.gesehen(); len(g) != 2 || g[0] != "/v2/versions/loader/26.2" || g[1] != "/v2/versions/loader/26.2/0.20.1/profile/json" {
		t.Errorf("Anfragen %v", g)
	}
	if v := neuesteFabricID(mcDir, "26.2"); v != id {
		t.Errorf("neuesteFabricID %q", v)
	}
}

// Das Profil des Dienstes passt nicht zur Anfrage: nichts wird geschrieben,
// auch kein leerer versions-Ordner bleibt zurück.
func TestInstallFabricFalschesProfil(t *testing.T) {
	cases := []struct{ name, body string }{
		{"falsche id", profilJSON("fabric-loader-0.19.9-26.2", "26.2")},
		{"andere id", profilJSON("evil", "26.2")},
		{"Pfad als id", profilJSON("..\\..\\x", "26.2")},
		{"falsches inheritsFrom", profilJSON("fabric-loader-0.20.1-26.2", "1.21.4")},
		{"ohne mainClass", `{"id":"fabric-loader-0.20.1-26.2","inheritsFrom":"26.2","libraries":[{}]}`},
		{"ohne Bibliotheken", `{"id":"fabric-loader-0.20.1-26.2","inheritsFrom":"26.2","mainClass":"x","libraries":[]}`},
		{"kein JSON", `<html>Fehlerseite</html>`},
		{"leer", ``},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := neueFabricAttrappe(t)
			a.liste = listeMit("0.20.1")
			a.profil = func(w http.ResponseWriter, _ *http.Request, _ string) { w.Write([]byte(c.body)) }
			mcDir, _, err := a.versuch(t, "26.2")
			if err == nil {
				t.Fatal("kein Fehler")
			}
			if fs := dateienUnter(t, mcDir); len(fs) != 0 {
				t.Errorf("geschrieben: %v", fs)
			}
			if _, err := os.Stat(filepath.Join(mcDir, "versions")); err == nil {
				if es, _ := os.ReadDir(filepath.Join(mcDir, "versions")); len(es) != 0 {
					t.Errorf("Rest im versions-Ordner: %v", es)
				}
			}
		})
	}
}

// Zu große Antworten (mit und ohne Content-Length) werden abgelehnt; genau
// am Limit geht es noch.
func TestInstallFabricZuGross(t *testing.T) {
	gross := strings.Repeat("x", fabricMaxBytes)
	t.Run("Profil mit Content-Length", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste = listeMit("0.20.1")
		a.profil = func(w http.ResponseWriter, _ *http.Request, _ string) {
			w.Header().Set("Content-Length", strconv.Itoa(len(gross)+1))
			w.Write([]byte(gross + "x"))
		}
		mcDir, _, err := a.versuch(t, "26.2")
		if err == nil || !strings.Contains(err.Error(), "zu groß") {
			t.Fatalf("Fehler %v", err)
		}
		if fs := dateienUnter(t, mcDir); len(fs) != 0 {
			t.Errorf("geschrieben: %v", fs)
		}
	})
	t.Run("Profil ohne Content-Length", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste = listeMit("0.20.1")
		a.profil = func(w http.ResponseWriter, _ *http.Request, _ string) {
			w.(http.Flusher).Flush() // Chunked: keine Länge im Kopf
			w.Write([]byte(gross + "x"))
		}
		mcDir, _, err := a.versuch(t, "26.2")
		if err == nil || !strings.Contains(err.Error(), "zu groß") {
			t.Fatalf("Fehler %v", err)
		}
		if fs := dateienUnter(t, mcDir); len(fs) != 0 {
			t.Errorf("geschrieben: %v", fs)
		}
	})
	t.Run("Liste", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste = func(w http.ResponseWriter, _ *http.Request) {
			w.(http.Flusher).Flush()
			w.Write([]byte("[" + strings.Repeat(" ", fabricMaxBytes) + "]"))
		}
		a.profil = profilMit("26.2")
		_, _, err := a.versuch(t, "26.2")
		if err == nil || !strings.Contains(err.Error(), "zu groß") {
			t.Fatalf("Fehler %v", err)
		}
	})
	t.Run("genau am Limit", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste = listeMit("0.20.1")
		id := "fabric-loader-0.20.1-26.2"
		pad := fabricMaxBytes - len(profilJSON(id, "26.2")) - 1
		a.profil = func(w http.ResponseWriter, _ *http.Request, _ string) {
			w.Write([]byte(profilJSON(id, "26.2") + strings.Repeat(" ", pad+1)))
		}
		_, res, err := a.versuch(t, "26.2")
		if err != nil || !res.Neu {
			t.Fatalf("am Limit: %v %+v", err, res)
		}
	})
}

// Netz- und Dienstfehler: verständlicher Fehler, nichts geschrieben.
func TestInstallFabricNetzfehler(t *testing.T) {
	t.Run("Dienst weg", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste, a.profil = listeMit("0.20.1"), profilMit("26.2")
		a.srv.Close()
		mcDir, _, err := a.versuch(t, "26.2")
		if err == nil || !strings.Contains(err.Error(), "nicht erreichbar") {
			t.Fatalf("Fehler %v", err)
		}
		if fs := dateienUnter(t, mcDir); len(fs) != 0 {
			t.Errorf("geschrieben: %v", fs)
		}
	})
	t.Run("500 bei der Liste", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste = func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "kaputt", 500) }
		_, _, err := a.versuch(t, "26.2")
		if err == nil || !strings.Contains(err.Error(), "500") {
			t.Fatalf("Fehler %v", err)
		}
	})
	t.Run("500 beim Profil", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste = listeMit("0.20.1")
		a.profil = func(w http.ResponseWriter, _ *http.Request, _ string) { http.Error(w, "kaputt", 500) }
		mcDir, _, err := a.versuch(t, "26.2")
		if err == nil || !strings.Contains(err.Error(), "500") {
			t.Fatalf("Fehler %v", err)
		}
		if fs := dateienUnter(t, mcDir); len(fs) != 0 {
			t.Errorf("geschrieben: %v", fs)
		}
	})
	t.Run("unbekannte Version", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste = func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "unbekannt", 404) }
		_, _, err := a.versuch(t, "26.2")
		if err == nil || !strings.Contains(err.Error(), "unterstützt Minecraft 26.2 nicht") {
			t.Fatalf("Fehler %v", err)
		}
	})
	t.Run("nur instabile Loader", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste = listeMit("!0.21.0-beta.1")
		_, _, err := a.versuch(t, "26.2")
		if err == nil || !strings.Contains(err.Error(), "keinen stabilen") {
			t.Fatalf("Fehler %v", err)
		}
	})
	t.Run("Antwort ist kein JSON", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste = func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<html>")) }
		_, _, err := a.versuch(t, "26.2")
		if err == nil {
			t.Fatal("kein Fehler")
		}
	})
	t.Run("abgebrochener Abbruch durch den Aufrufer", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste, a.profil = listeMit("0.20.1"), profilMit("26.2")
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := installFabric(ctx, a.srv.Client(), a.srv.URL, t.TempDir(), "26.2")
		if err == nil {
			t.Fatal("kein Fehler")
		}
	})
}

// Pfadtricks: Minecraft-Version und Loader-Version vom Dienst dürfen nie aus
// versions heraus zeigen; geschrieben wird nur an die eine Stelle.
func TestInstallFabricPfadtricks(t *testing.T) {
	a := neueFabricAttrappe(t)
	a.liste, a.profil = listeMit("0.20.1"), profilMit("26.2")
	for _, mc := range []string{"", "..", "../26.2", "26.2/../..", `26.2\..\..`, "26.2/x", "26.2?x=1", "26.2#", "26.2 ", " 26.2", "26.2\x00", "con:", "a" + strings.Repeat("1", 60)} {
		dir := t.TempDir()
		_, err := installFabric(t.Context(), a.srv.Client(), a.srv.URL, dir, mc)
		if err == nil {
			t.Errorf("mc %q: kein Fehler", mc)
		}
		if fs := dateienUnter(t, dir); len(fs) != 0 {
			t.Errorf("mc %q: geschrieben %v", mc, fs)
		}
	}
	if g := a.gesehen(); len(g) != 0 {
		t.Errorf("ungültige Versionen erreichten den Dienst: %v", g)
	}

	// Loader-Versionen des Dienstes mit Pfadanteilen werden nicht benutzt.
	for _, loader := range []string{"../../evil", "0.20.1/../../x", `0.20.1\..\x`, "0.20.1 ", "0.20.1%2f..", ""} {
		b := neueFabricAttrappe(t)
		b.liste, b.profil = listeMit(loader), profilMit("26.2")
		parent := t.TempDir()
		mcDir := filepath.Join(parent, ".minecraft")
		if err := os.Mkdir(mcDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := installFabric(t.Context(), b.srv.Client(), b.srv.URL, mcDir, "26.2")
		if err == nil {
			t.Errorf("Loader %q: kein Fehler", loader)
		}
		if fs := dateienUnter(t, parent); len(fs) != 0 {
			t.Errorf("Loader %q: geschrieben %v", loader, fs)
		}
		if g := b.gesehen(); len(g) != 1 {
			t.Errorf("Loader %q: Profil angefragt: %v", loader, g)
		}
	}

	// fabricZiel direkt: nur Namen, die genau ein Ordner unter versions sind.
	mcDir := t.TempDir()
	for _, id := range []string{"", "..", "fabric-loader-0.20.1-26.2/..", `fabric-loader-0.20.1-..\x`, "fabric-loader-0.20.1-26.2\x00", "../fabric-loader-0.20.1-26.2",
		"fabric-loader-0.20.1-", "fabric-loader-x-26.2", "other-0.20.1-26.2", "fabric-loader-0.20.1-26.2/x"} {
		if _, _, err := fabricZiel(mcDir, id); err == nil {
			t.Errorf("fabricZiel(%q): kein Fehler", id)
		}
	}
	if d, f, err := fabricZiel(mcDir, "fabric-loader-0.20.1-26.2"); err != nil ||
		d != filepath.Join(mcDir, "versions", "fabric-loader-0.20.1-26.2") || f != filepath.Join(d, "fabric-loader-0.20.1-26.2.json") {
		t.Errorf("fabricZiel gültig: %q %q %v", d, f, err)
	}
}

// Eine Verknüpfung als Zielordner wird nicht benutzt (Pfad-Whitelist).
func TestInstallFabricVerweisAlsZielordner(t *testing.T) {
	a := neueFabricAttrappe(t)
	a.liste, a.profil = listeMit("0.20.1"), profilMit("26.2")
	mcDir := t.TempDir()
	woanders := t.TempDir()
	if err := os.MkdirAll(filepath.Join(mcDir, "versions"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(mcDir, "versions", "fabric-loader-0.20.1-26.2")
	if err := os.Symlink(woanders, link); err != nil {
		// Ohne Symlink-Recht unter Windows: Verzeichnisverknüpfung (Junction).
		if runtime.GOOS != "windows" {
			t.Skipf("Symlinks nicht möglich: %v", err)
		}
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, woanders).CombinedOutput(); err != nil {
			t.Skipf("weder Symlink noch Junction möglich: %v %s", err, out)
		}
	}
	_, err := installFabric(t.Context(), a.srv.Client(), a.srv.URL, mcDir, "26.2")
	if err == nil {
		t.Fatal("kein Fehler")
	}
	if fs := dateienUnter(t, woanders); len(fs) != 0 {
		t.Errorf("durch den Verweis geschrieben: %v", fs)
	}
}

// Vorhandene Dateien werden nie überschrieben: eine passende bleibt (Neu
// false, kein Profil geladen), eine unpassende ist ein Fehler.
func TestInstallFabricVorhandeneDatei(t *testing.T) {
	id := "fabric-loader-0.20.1-26.2"
	t.Run("passend", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste, a.profil = listeMit("0.20.1"), profilMit("26.2")
		mcDir := t.TempDir()
		p := filepath.Join(mcDir, "versions", id, id+".json")
		os.MkdirAll(filepath.Dir(p), 0o755)
		alt := profilJSON(id, "26.2") + "\n" // vom Nutzer, leicht anders
		os.WriteFile(p, []byte(alt), 0o644)
		res, err := installFabric(t.Context(), a.srv.Client(), a.srv.URL, mcDir, "26.2")
		if err != nil || res.Neu || res.ID != id {
			t.Fatalf("%v %+v", err, res)
		}
		if got, _ := os.ReadFile(p); string(got) != alt {
			t.Errorf("Datei verändert: %q", got)
		}
		if g := a.gesehen(); len(g) != 1 {
			t.Errorf("Profil trotzdem geladen: %v", g)
		}
	})
	t.Run("unpassend", func(t *testing.T) {
		for name, inhalt := range map[string]string{
			"leer": "", "Müll": "{kaputt", "fremde id": profilJSON("anders", "26.2"), "fremdes mc": profilJSON(id, "1.21.4"),
		} {
			t.Run(name, func(t *testing.T) {
				a := neueFabricAttrappe(t)
				a.liste, a.profil = listeMit("0.20.1"), profilMit("26.2")
				mcDir := t.TempDir()
				p := filepath.Join(mcDir, "versions", id, id+".json")
				os.MkdirAll(filepath.Dir(p), 0o755)
				os.WriteFile(p, []byte(inhalt), 0o644)
				_, err := installFabric(t.Context(), a.srv.Client(), a.srv.URL, mcDir, "26.2")
				if err == nil || !strings.Contains(err.Error(), "nicht überschrieben") {
					t.Fatalf("Fehler %v", err)
				}
				if got, _ := os.ReadFile(p); string(got) != inhalt {
					t.Errorf("Datei verändert: %q", got)
				}
			})
		}
	})
	t.Run("Ordner statt Datei", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste, a.profil = listeMit("0.20.1"), profilMit("26.2")
		mcDir := t.TempDir()
		os.MkdirAll(filepath.Join(mcDir, "versions", id, id+".json"), 0o755)
		if _, err := installFabric(t.Context(), a.srv.Client(), a.srv.URL, mcDir, "26.2"); err == nil {
			t.Fatal("kein Fehler")
		}
	})
	t.Run("Datei entsteht währenddessen", func(t *testing.T) {
		a := neueFabricAttrappe(t)
		a.liste = listeMit("0.20.1")
		mcDir := t.TempDir()
		p := filepath.Join(mcDir, "versions", id, id+".json")
		a.profil = func(w http.ResponseWriter, _ *http.Request, _ string) {
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte("vom Launcher"), 0o644)
			w.Write([]byte(profilJSON(id, "26.2")))
		}
		_, err := installFabric(t.Context(), a.srv.Client(), a.srv.URL, mcDir, "26.2")
		if err == nil {
			t.Fatal("kein Fehler")
		}
		if got, _ := os.ReadFile(p); string(got) != "vom Launcher" {
			t.Errorf("Datei verändert: %q", got)
		}
		if fs := dateienUnter(t, mcDir); len(fs) != 1 {
			t.Errorf("Reste: %v", fs)
		}
	})
}

// Scheitert das Schreiben, bleibt weder eine temporäre Datei noch ein neu
// angelegter, leerer Versionsordner zurück; ein schon vorhandener Ordner bleibt.
func TestFabricSchreibeAufraeumen(t *testing.T) {
	daten := []byte(profilJSON("fabric-loader-0.20.1-26.2", "26.2"))
	// Ziel liegt in einem Unterordner, den es nicht gibt: rename scheitert.
	wurzel := t.TempDir()
	neu := filepath.Join(wurzel, "versions", "fabric-loader-0.20.1-26.2")
	if err := fabricSchreibe(neu, filepath.Join(neu, "fehlt", "x.json"), daten); err == nil {
		t.Fatal("kein Fehler")
	}
	if _, err := os.Stat(neu); err == nil {
		t.Errorf("neuer Ordner blieb zurück: %v", dateienUnter(t, wurzel))
	}
	// Vorhandener Ordner (mit anderem Inhalt) bleibt, ohne Reste.
	alt := filepath.Join(wurzel, "versions", "vorhanden")
	os.MkdirAll(alt, 0o755)
	os.WriteFile(filepath.Join(alt, "anderes.json"), []byte("{}"), 0o644)
	if err := fabricSchreibe(alt, filepath.Join(alt, "fehlt", "x.json"), daten); err == nil {
		t.Fatal("kein Fehler")
	}
	if fs := dateienUnter(t, alt); len(fs) != 1 || fs[0] != "anderes.json" {
		t.Errorf("Ordner verändert: %v", fs)
	}
}

// Ohne .minecraft-Ordner wird nichts angelegt; der Dienst muss HTTPS sein.
func TestInstallFabricVoraussetzungen(t *testing.T) {
	a := neueFabricAttrappe(t)
	a.liste, a.profil = listeMit("0.20.1"), profilMit("26.2")
	dir := filepath.Join(t.TempDir(), ".minecraft")
	if _, err := installFabric(t.Context(), a.srv.Client(), a.srv.URL, dir, "26.2"); err == nil || !strings.Contains(err.Error(), "einmal starten") {
		t.Fatalf("Fehler %v", err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error(".minecraft wurde angelegt")
	}
	klar := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("Klartext-Anfrage") }))
	defer klar.Close()
	if _, err := installFabric(t.Context(), klar.Client(), klar.URL, t.TempDir(), "26.2"); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("http: %v", err)
	}
}

// Weiterleitungen nur zum selben Host über HTTPS.
func TestFabricWeiterleitung(t *testing.T) {
	ziel := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("[]")) }))
	defer ziel.Close()
	quelle := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, ziel.URL+"/x", http.StatusFound)
	}))
	defer quelle.Close()
	c := fabricHTTP()
	c.Transport = quelle.Client().Transport
	if _, err := fabricHole(t.Context(), c, quelle.URL+"/v2/x"); err == nil || !strings.Contains(err.Error(), "abgelehnt") {
		t.Fatalf("fremder Host: %v", err)
	}
	klartext := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("[]")) }))
	defer klartext.Close()
	quelle2 := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, klartext.URL, http.StatusFound)
	}))
	defer quelle2.Close()
	c.Transport = quelle2.Client().Transport
	if _, err := fabricHole(t.Context(), c, quelle2.URL); err == nil || !strings.Contains(err.Error(), "abgelehnt") {
		t.Fatalf("Klartext: %v", err)
	}
}

func TestVersionVergleich(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"0.20.1", "0.20.1", 0}, {"0.20.1", "0.19.9", 1}, {"0.9.9", "0.10.0", -1}, {"1.0", "0.99.99", 1},
		{"0.20.1", "0.20.1-beta.1", 1}, {"0.20.1-beta.1", "0.20.1", -1}, {"0.20", "0.20.0", 0},
	} {
		if got := versionVergleich(c.a, c.b); got != c.want {
			t.Errorf("%s ? %s = %d, erwartet %d", c.a, c.b, got, c.want)
		}
	}
}

// Echter Test gegen meta.fabricmc.net, nur mit WANDERWELT_ECHTTEST=1 und
// immer in einem Scratch-Ordner (nie im echten .minecraft).
func TestInstallFabricEcht(t *testing.T) {
	if os.Getenv("WANDERWELT_ECHTTEST") != "1" {
		t.Skip("WANDERWELT_ECHTTEST=1 nicht gesetzt")
	}
	mcDir := t.TempDir()
	mc := os.Getenv("WANDERWELT_ECHTTEST_MC")
	if mc == "" {
		mc = "26.2"
	}
	res, err := installFabric(t.Context(), fabricHTTP(), fabricMetaURL, mcDir, mc)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(res.Datei)
	if err != nil {
		t.Fatal(err)
	}
	if err := pruefeFabricProfil(data, res.ID, mc); err != nil {
		t.Fatal(err)
	}
	t.Logf("echt: %s (%d Bytes) in %s", res.ID, len(data), res.Datei)
	// Zweiter Lauf lässt die Datei in Ruhe.
	res2, err := installFabric(t.Context(), fabricHTTP(), fabricMetaURL, mcDir, mc)
	if err != nil || res2.Neu || res2.ID != res.ID {
		t.Fatalf("zweiter Lauf: %v %+v", err, res2)
	}
}
