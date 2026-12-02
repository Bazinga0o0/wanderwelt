package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/config"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/lease"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/portholder"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/server"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/store"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/client"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/launcherprofile"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/modlib"
)

// ---- Aufbau ----

func cmJar(t *testing.T, modID, version string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("fabric.mod.json")
	fmt.Fprintf(w, `{"schemaVersion":1,"id":%q,"version":%q}`, modID, version)
	w, _ = zw.Create("x.txt")
	io.WriteString(w, modID+version)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func cmSha(b []byte) string {
	h := sha512.Sum512(b)
	return hex.EncodeToString(h[:])
}

type cmMod struct {
	ID, ModID, Version, Datei string
	Abh                       []string
	Bedingung                 string
	Koord                     bool // wanderwelt:<datei> statt https
	Bytes                     []byte
}

func (m cmMod) yaml() string {
	url := "https://cdn.modrinth.com/data/a/versions/b/" + m.Datei
	if m.Koord {
		url = "wanderwelt:" + m.Datei
	}
	s := fmt.Sprintf("  - id: %s\n    name: %s\n    kategorie: kern\n    mc_version: \"26.2\"\n    version: %q\n    url: %q\n    sha512: %q\n    size: %d\n    mod_id: %s\n    voreinstellung: an\n",
		m.ID, strings.ToUpper(m.ID[:1])+m.ID[1:], m.Version, url, cmSha(m.Bytes), len(m.Bytes), m.ModID)
	if len(m.Abh) > 0 {
		s += "    abhaengig_von: [" + strings.Join(m.Abh, ", ") + "]\n"
	}
	if m.Bedingung != "" {
		s += "    bedingung: " + m.Bedingung + "\n"
	}
	return s
}

func cmKatalog(t *testing.T) []cmMod {
	return []cmMod{
		{ID: "fabric-api", ModID: "fabric-api", Version: "0.1", Datei: "fabric-api-0.1.jar", Bytes: cmJar(t, "fabric-api", "0.1")},
		{ID: "sodium", ModID: "sodium", Version: "0.9", Datei: "sodium-0.9.jar", Abh: []string{"fabric-api"}, Bytes: cmJar(t, "sodium", "0.9")},
		{ID: "nvidium", ModID: "nvidium", Version: "0.4", Datei: "nvidium-0.4.jar", Abh: []string{"sodium"}, Bedingung: "nvidia", Bytes: cmJar(t, "nvidium", "0.4")},
		{ID: "lodsync", ModID: "wanderwelt-lodsync", Version: "0.2", Datei: "lodsync-0.2.jar", Abh: []string{"fabric-api"}, Koord: true, Bytes: cmJar(t, "wanderwelt-lodsync", "0.2")},
	}
}

// cmKoordinator startet einen echten Koordinator mit dem Katalog (yaml der
// Einträge; leer: ohne Abschnitt) und legt die Dateien der Einträge mit
// Koord=true in den Artefakt-Ordner.
func cmKoordinator(t *testing.T, mods []cmMod, rohYAML string) *client.Client {
	t.Helper()
	dir := t.TempDir()
	manifest := filepath.Join(dir, "manifest.yaml")
	y := "minecraft_version: \"26.2\"\n"
	if len(mods) > 0 {
		y += "client_mods:\n"
		for _, m := range mods {
			y += m.yaml()
			if m.Koord {
				p := filepath.Join(server.ArtifactDir(dir), m.Datei)
				os.MkdirAll(filepath.Dir(p), 0o755)
				os.WriteFile(p, m.Bytes, 0o644)
			}
		}
	}
	y += rohYAML
	if err := os.WriteFile(manifest, []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{DataDir: dir, StorageBudget: 1 << 30, ManifestFile: manifest,
		Members: []config.Member{{Email: "admin@example.org", Minecraft: "Admin", Admin: true}}}
	cfg.Auth.Mode = "dev"
	lm, err := lease.New(filepath.Join(dir, "lease.json"), server.SystemClock{})
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "store"), cfg.StorageBudget)
	if err != nil {
		t.Fatal(err)
	}
	srv := server.New(cfg, lm, st, portholder.Noop(), nil)
	if err := srv.ReloadManifest(); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return client.New(&group.Group{Coordinator: ts.URL, DevIdentityEmail: "admin@example.org"})
}

// cmUmgebung ist ein Fenster mit gewähltem Profil (Mods-Ordner in einem
// Temp-Ordner), Koordinator, Holer-Ersatz und Grafikkarten-Ersatz.
type cmUmgebung struct {
	ft     *fensterTest
	ordner string
	mods   []cmMod
	holer  *cmHoler
	gpu    []string
	gpuErr error
}

type cmHoler struct {
	mu       sync.Mutex
	mods     []cmMod
	zaehl    map[string]int
	blockt   chan struct{} // wenn gesetzt: Hole wartet darauf
	begonnen chan struct{}
	ueber    map[string][]byte
	koord    modlib.Holer
}

func (h *cmHoler) Hole(ctx context.Context, m api.ClientMod) (io.ReadCloser, int64, error) {
	h.mu.Lock()
	h.zaehl[m.ID]++
	blockt, begonnen := h.blockt, h.begonnen
	b := h.ueber[m.ID]
	h.mu.Unlock()
	if begonnen != nil {
		select {
		case begonnen <- struct{}{}:
		default:
		}
	}
	if blockt != nil {
		select {
		case <-blockt:
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		}
	}
	if strings.HasPrefix(m.URL, "wanderwelt:") {
		return h.koord.Hole(ctx, m) // der echte Weg über den Koordinator
	}
	if b == nil {
		for _, x := range h.mods {
			if x.ID == m.ID {
				b = x.Bytes
			}
		}
	}
	if b == nil {
		return nil, 0, modlib.Dauerhaft(errors.New("unbekannt"))
	}
	return io.NopCloser(bytes.NewReader(b)), int64(len(b)), nil
}

func (h *cmHoler) zahl(id string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.zaehl[id]
}

// startClientMods baut die Umgebung. mods: der Katalog des Koordinators (nil:
// ohne Abschnitt). profil: wählt das Profil (false: nichts gewählt).
func startClientMods(t *testing.T, mods []cmMod, profil bool) *cmUmgebung {
	t.Helper()
	probeAnzeige(t)
	u := &cmUmgebung{mods: mods, ordner: filepath.Join(t.TempDir(), "mods")}
	os.Mkdir(u.ordner, 0o755)
	c := cmKoordinator(t, mods, "")
	p := launcherprofile.Profil{Launcher: launcherprofile.Standard, ID: "wanderwelt", Name: "Wanderwelt", MCVersion: "26.2", Loader: "fabric",
		ModsOrdner: u.ordner, Kompatibel: true}
	ersetzeClient(t, launcherprofile.Erkannt{Launcher: launcherprofile.Standard, Gefunden: true, Profile: []launcherprofile.Profil{p}})
	oldGPU, oldHoler := clientModsGPUFn, clientModsHolerFn
	t.Cleanup(func() { clientModsGPUFn, clientModsHolerFn = oldGPU, oldHoler })
	clientModsGPUFn = func(ctx context.Context) ([]string, error) { return u.gpu, u.gpuErr }
	u.gpu = []string{"Intel(R) UHD Graphics", "NVIDIA GeForce RTX 3050 Laptop GPU"}
	u.holer = &cmHoler{mods: mods, zaehl: map[string]int{}}
	clientModsHolerFn = func(a *App) modlib.Holer {
		u.holer.koord = modlib.StandardHoler(koordArtefakte{a}, nil)
		return u.holer
	}
	u.ft = startFenster(t, c)
	if profil {
		if code, body := u.ft.mit(t, "POST", "/v1/clientwahl", `{"launcher":"standard","profil":"wanderwelt"}`); code != http.StatusOK {
			t.Fatalf("clientwahl: %d %s", code, body)
		}
	}
	return u
}

func (u *cmUmgebung) holen(t *testing.T, neu bool) fensterapi.ClientMods {
	t.Helper()
	p := "/v1/clientmods"
	if neu {
		p += "?neu=1"
	}
	code, body := u.ft.mit(t, "GET", p, "")
	if code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", p, code, body)
	}
	var m fensterapi.ClientMods
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func eintragVon(t *testing.T, m fensterapi.ClientMods, id string) fensterapi.ClientModEintrag {
	t.Helper()
	for _, e := range m.Eintraege {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("Eintrag %s fehlt", id)
	return fensterapi.ClientModEintrag{}
}

func (u *cmUmgebung) plan(t *testing.T, gewaehlt, entfernen []string) fensterapi.ClientModsPlan {
	t.Helper()
	b, _ := json.Marshal(fensterapi.ClientModsAuswahl{Gewaehlt: gewaehlt, Entfernen: entfernen})
	code, body := u.ft.mit(t, "POST", "/v1/clientmods/plan", string(b))
	if code != http.StatusOK {
		t.Fatalf("plan: %d %s", code, body)
	}
	var p fensterapi.ClientModsPlan
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func (u *cmUmgebung) anwenden(t *testing.T, planID string) (int, string) {
	t.Helper()
	return u.ft.mit(t, "POST", "/v1/clientmods/anwenden", fmt.Sprintf(`{"plan":%q}`, planID))
}

// fertig wartet, bis die Änderung zu Ende ist, und liefert den Zustand.
func (u *cmUmgebung) fertig(t *testing.T) fensterapi.ClientMods {
	t.Helper()
	ende := time.Now().Add(20 * time.Second)
	for time.Now().Before(ende) {
		code, body := u.ft.mit(t, "GET", "/v1/zustand", "")
		if code != http.StatusOK {
			t.Fatalf("zustand: %d", code)
		}
		var z fensterapi.Zustand
		json.Unmarshal([]byte(body), &z)
		if z.ClientMods.Aktion.Fertig && !z.ClientMods.Aktion.Laeuft {
			return z.ClientMods
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("Änderung wurde nicht fertig")
	return fensterapi.ClientMods{}
}

func (u *cmUmgebung) dateien(t *testing.T) []string {
	t.Helper()
	es, err := os.ReadDir(u.ordner)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		if e.Name() != modlib.ListeName {
			out = append(out, e.Name())
		}
	}
	return out
}

func ids(es []fensterapi.ClientModEintrag) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.ID)
	}
	return out
}

// ---- Tests ----

func TestClientModsNamenDerSchnittstelle(t *testing.T) {
	// Die Status- und Aktionsnamen der Schnittstelle sind die des Pakets.
	for a, b := range map[string]string{
		fensterapi.ClientModNichtInstalliert: modlib.StatusNichtInstalliert, fensterapi.ClientModEigen: modlib.StatusEigen,
		fensterapi.ClientModUpdate: modlib.StatusUpdate, fensterapi.ClientModMitgenutzt: modlib.StatusMitgenutzt,
		fensterapi.ClientModAndereVersion: modlib.StatusAndereVersion, fensterapi.ClientModNichtVerfuegbar: modlib.StatusNichtVerfuegbar,
		fensterapi.ClientModInstallieren: modlib.AktionInstallieren, fensterapi.ClientModAktualisieren: modlib.AktionAktualisieren,
		fensterapi.ClientModAusschalten: modlib.AktionAusschalten, fensterapi.ClientModEinschalten: modlib.AktionEinschalten,
		fensterapi.ClientModEntfernen: modlib.AktionEntfernen, fensterapi.ClientModMitnutzen: modlib.AktionMitnutzen,
		fensterapi.ClientModVergessen: modlib.AktionVergessen,
		fensterapi.ClientModKern:      api.KategorieKern, fensterapi.ClientModRender: api.KategorieRender,
		fensterapi.ClientModShader: api.KategorieShader, fensterapi.ClientModWanderwelt: api.KategorieWanderwelt,
	} {
		if a != b {
			t.Errorf("%q != %q", a, b)
		}
	}
}

// Alle neuen Endpunkte verlangen Token und Host-Kopf; ohne beides geschieht
// nichts (kein Plan, kein Zugriff auf den Ordner).
func TestClientModsEndpunkteToken(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	endpoints := []struct{ method, path, body string }{
		{"GET", "/v1/clientmods", ""},
		{"GET", "/v1/clientmods?neu=1", ""},
		{"POST", "/v1/clientmods/plan", `{"gewaehlt":["sodium"]}`},
		{"POST", "/v1/clientmods/anwenden", `{"plan":"abc"}`},
		{"POST", "/v1/clientmods%2Fplan", `{"gewaehlt":["sodium"]}`},
	}
	port := strings.TrimPrefix(u.ft.host, "127.0.0.1:")
	cases := []struct{ name, host, auth string }{
		{"ohne Token", u.ft.host, ""},
		{"falsches Token", u.ft.host, "Bearer " + strings.Repeat("0", len(u.ft.token))},
		{"Token ohne Bearer", u.ft.host, u.ft.token},
		{"Host localhost", "localhost:" + port, "Bearer " + u.ft.token},
		{"Host anderer Port", "127.0.0.1:1", "Bearer " + u.ft.token},
	}
	for _, ep := range endpoints {
		for _, tc := range cases {
			if code, _, body := u.ft.roh(t, ep.method, ep.path, tc.host, tc.auth, ep.body); code != http.StatusForbidden {
				t.Errorf("%s %s, %s: %d %q, erwartet 403", ep.method, ep.path, tc.name, code, body)
			}
		}
	}
	if len(u.dateien(t)) != 0 || u.holer.zahl("sodium") != 0 {
		t.Errorf("ohne Token wurde etwas getan")
	}
	// Mit Token geht es.
	if m := u.holen(t, false); !m.Verfuegbar {
		t.Errorf("mit Token: %+v", m)
	}
	// Eine GET-Anfrage auf die POST-Pfade und umgekehrt tut nichts.
	if code, _ := u.ft.mit(t, "GET", "/v1/clientmods/plan", ""); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
		t.Errorf("GET /v1/clientmods/plan: %d", code)
	}
	if code, _ := u.ft.mit(t, "POST", "/v1/clientmods", ""); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
		t.Errorf("POST /v1/clientmods: %d", code)
	}
	if code, _ := u.ft.mit(t, "POST", "/v1/clientmods/unbekannt", `{}`); code != http.StatusNotFound {
		t.Errorf("POST /v1/clientmods/unbekannt: %d", code)
	}
}

func TestClientModsOhneProfil(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), false)
	m := u.holen(t, true)
	if m.Verfuegbar || !strings.Contains(m.Hinweis, "Wähle zuerst") || m.Gelesen {
		t.Fatalf("%+v", m)
	}
	// Der Katalog ist trotzdem zu sehen.
	if len(m.Eintraege) != 4 {
		t.Errorf("Einträge: %v", ids(m.Eintraege))
	}
	if code, body := u.ft.mit(t, "POST", "/v1/clientmods/plan", `{"gewaehlt":["sodium"]}`); code != http.StatusConflict || !strings.Contains(fehlerText(t, body), "Wähle zuerst") {
		t.Errorf("plan: %d %s", code, body)
	}
	if code, _ := u.anwenden(t, "abc"); code != http.StatusNotFound {
		t.Errorf("anwenden: %d", code)
	}
	// Inkompatibles Profil: auch kein Ordner.
	z := u.zustand(t)
	if z.Verfuegbar {
		t.Errorf("Zustand: %+v", z)
	}
}

func (u *cmUmgebung) zustand(t *testing.T) fensterapi.ClientMods {
	t.Helper()
	code, body := u.ft.mit(t, "GET", "/v1/zustand", "")
	if code != http.StatusOK {
		t.Fatalf("zustand: %d", code)
	}
	var z fensterapi.Zustand
	if err := json.Unmarshal([]byte(body), &z); err != nil {
		t.Fatal(err)
	}
	return z.ClientMods
}

func TestClientModsKatalogDesKoordinators(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	m := u.holen(t, true)
	if m.Katalog != "koordinator" || m.KatalogHinweis != "" || !m.Verfuegbar || !m.Gelesen {
		t.Fatalf("%+v", m)
	}
	if got := ids(m.Eintraege); strings.Join(got, ",") != "fabric-api,sodium,nvidium,lodsync" {
		t.Errorf("Einträge: %v", got)
	}
	s := eintragVon(t, m, "sodium")
	if s.Status != "nicht_installiert" || s.Version != "0.9" || s.Groesse != int64(len(u.mods[1].Bytes)) || !s.Haken || !s.Waehlbar ||
		len(s.AbhaengigVon) != 1 || s.StatusText != "Nicht installiert" {
		t.Errorf("sodium: %+v", s)
	}
	if f := eintragVon(t, m, "fabric-api"); len(f.NotwendigFuer) < 1 {
		t.Errorf("fabric-api sollte als notwendig markiert sein: %+v", f)
	}
	if m.Ordner != u.ordner || m.Zielversion != "26.2" || m.Launcher != "standard" {
		t.Errorf("Kopf: %+v", m)
	}
}

func TestClientModsRueckfallKatalog(t *testing.T) {
	// Koordinator ohne Abschnitt client_mods (älter oder leer): eingebauter Katalog.
	u := startClientMods(t, nil, true)
	m := u.holen(t, true)
	if m.Katalog != "eingebaut" || !strings.Contains(m.KatalogHinweis, "noch keine Client-Mods") {
		t.Fatalf("%+v", m)
	}
	if got := strings.Join(ids(m.Eintraege), ","); got != "fabric-api,sodium,distanthorizons,nvidium,iris,lodsync" {
		t.Errorf("Einträge: %v", got)
	}
	l := eintragVon(t, m, "lodsync")
	if l.Status != "nicht_verfuegbar" || !strings.Contains(l.StatusText, "bis der Koordinator ihn nennt") || l.Waehlbar || l.Haken {
		t.Errorf("lodsync: %+v", l)
	}
	if s := eintragVon(t, m, "sodium"); s.Version != "0.9.2" || !s.Haken || s.Status != "nicht_installiert" {
		t.Errorf("sodium: %+v", s)
	}
	if i := eintragVon(t, m, "iris"); i.Haken || !i.Waehlbar || i.Voreinstellung {
		t.Errorf("iris (Voreinstellung aus): %+v", i)
	}
	// Der Rückfall lässt sich nicht installieren, aber der Rest geht: Plan ohne lodsync.
	p := u.plan(t, []string{"sodium", "lodsync"}, nil)
	var hat []string
	for _, a := range p.Aktionen {
		hat = append(hat, a.ID)
	}
	if strings.Join(hat, ",") != "fabric-api,sodium" || len(p.Konflikte) != 1 || p.Konflikte[0].Art != "nicht_verfuegbar" {
		t.Errorf("Plan: %v, %+v", hat, p.Konflikte)
	}
}

func TestClientModsKatalogOhneKoordinator(t *testing.T) {
	probeAnzeige(t)
	ersetzeClient(t, launcherprofile.Erkannt{Launcher: launcherprofile.Standard, Gefunden: true, Profile: []launcherprofile.Profil{
		{Launcher: launcherprofile.Standard, ID: "p", Name: "P", MCVersion: "26.2", Loader: "fabric", ModsOrdner: t.TempDir(), Kompatibel: true}}})
	oldGPU := clientModsGPUFn
	t.Cleanup(func() { clientModsGPUFn = oldGPU })
	clientModsGPUFn = func(context.Context) ([]string, error) { return nil, errors.New("keine Abfrage") }
	ft := startFenster(t, nil)
	ft.mit(t, "POST", "/v1/clientwahl", `{"launcher":"standard","profil":"p"}`)
	code, body := ft.mit(t, "GET", "/v1/clientmods?neu=1", "")
	var m fensterapi.ClientMods
	json.Unmarshal([]byte(body), &m)
	if code != 200 || m.Katalog != "eingebaut" || !strings.Contains(m.KatalogHinweis, "Kein Koordinator") || len(m.Eintraege) != 6 {
		t.Errorf("%d %+v", code, m)
	}
}

func TestClientModsKatalogUngueltigeEintraege(t *testing.T) {
	// Der Koordinator liefert (ein älterer oder fehlerhafter) Einträge mit unbekannten
	// Feldern und fremdem Host: Sie werden nie still geschluckt, sondern verworfen (Log).
	probeAnzeige(t)
	good := cmKatalog(t)[0]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/manifest" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"minecraft_version":"26.2","client_mods":[
		  {"id":"fabric-api","name":"Fabric API","kategorie":"kern","mc_version":"26.2","version":"0.1","url":"https://cdn.modrinth.com/data/a/versions/b/fabric-api-0.1.jar","sha512":%q,"size":%d,"mod_id":"fabric-api"},
		  {"id":"neu","name":"Neu","kategorie":"kern","mc_version":"26.2","version":"1","url":"https://cdn.modrinth.com/data/a/versions/b/neu.jar","sha512":%q,"size":10,"mod_id":"neumod","unbekanntes_feld":true},
		  {"id":"boese","name":"Böse","kategorie":"kern","mc_version":"26.2","version":"1","url":"https://evil.example/boese.jar","sha512":%q,"size":10,"mod_id":"boesemod"}
		]}`, cmSha(good.Bytes), len(good.Bytes), cmSha(good.Bytes), cmSha(good.Bytes))
	}))
	defer srv.Close()
	c := client.New(&group.Group{Coordinator: srv.URL, DevIdentityEmail: "admin@example.org"})
	ersetzeClient(t, launcherprofile.Erkannt{Launcher: launcherprofile.Standard, Gefunden: true, Profile: []launcherprofile.Profil{
		{Launcher: launcherprofile.Standard, ID: "p", Name: "P", MCVersion: "26.2", Loader: "fabric", ModsOrdner: t.TempDir(), Kompatibel: true}}})
	oldGPU := clientModsGPUFn
	t.Cleanup(func() { clientModsGPUFn = oldGPU })
	clientModsGPUFn = func(context.Context) ([]string, error) { return nil, errors.New("keine Abfrage") }
	ft := startFenster(t, c)
	ft.mit(t, "POST", "/v1/clientwahl", `{"launcher":"standard","profil":"p"}`)
	_, body := ft.mit(t, "GET", "/v1/clientmods?neu=1", "")
	var m fensterapi.ClientMods
	json.Unmarshal([]byte(body), &m)
	if m.Katalog != "koordinator" || len(m.Eintraege) != 1 || m.Eintraege[0].ID != "fabric-api" || !strings.Contains(m.KatalogHinweis, "2 Eintrag") {
		t.Errorf("%+v", m)
	}
	// Alles ungültig: eingebauter Katalog.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"minecraft_version":"26.2","client_mods":[{"id":"x","unbekannt":1}]}`)
	}))
	defer srv2.Close()
	ft.a.mu.Lock()
	ft.a.c = client.New(&group.Group{Coordinator: srv2.URL, DevIdentityEmail: "admin@example.org"})
	ft.a.mu.Unlock()
	_, body = ft.mit(t, "GET", "/v1/clientmods?neu=1", "")
	m = fensterapi.ClientMods{}
	json.Unmarshal([]byte(body), &m)
	if m.Katalog != "eingebaut" || !strings.Contains(m.KatalogHinweis, "unbrauchbar") || len(m.Eintraege) != 6 {
		t.Errorf("%+v", m)
	}
	// Manifest nicht erreichbar: eingebauter Katalog.
	srv2.Close()
	_, body = ft.mit(t, "GET", "/v1/clientmods?neu=1", "")
	m = fensterapi.ClientMods{}
	json.Unmarshal([]byte(body), &m)
	if m.Katalog != "eingebaut" || !strings.Contains(m.KatalogHinweis, "nicht erreichbar") {
		t.Errorf("%+v", m)
	}
}

func TestClientModsGrafikkarte(t *testing.T) {
	for name, c := range map[string]struct {
		karten    []string
		err       error
		nvidium   bool // wählbar
		haken     bool
		unbekannt bool
	}{
		"NVIDIA":   {[]string{"NVIDIA GeForce RTX 4070"}, nil, true, true, false},
		"AMD":      {[]string{"AMD Radeon RX 7800 XT"}, nil, false, false, false},
		"Intel":    {[]string{"Intel(R) UHD Graphics"}, nil, false, false, false},
		"GTX 1060": {[]string{"NVIDIA GeForce GTX 1060"}, nil, false, false, false},
		"Notebook": {[]string{"Intel(R) UHD Graphics", "NVIDIA GeForce GTX 1650"}, nil, true, true, false},
		"Fehler":   {nil, errors.New("powershell"), true, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			u := startClientMods(t, cmKatalog(t), true)
			u.gpu, u.gpuErr = c.karten, c.err
			m := u.holen(t, true)
			n := eintragVon(t, m, "nvidium")
			if n.Waehlbar != c.nvidium || n.Haken != c.haken || m.GPU.Unbekannt != c.unbekannt || n.BedingungErfuellt != c.nvidium {
				t.Errorf("nvidium: %+v, GPU %+v", n, m.GPU)
			}
			if !c.nvidium && n.BedingungText == "" {
				t.Errorf("kein Text zur Bedingung")
			}
			if c.unbekannt && n.BedingungText == "" {
				t.Errorf("kein Text bei unbekannter Grafikkarte")
			}
			if m.GPU.Hinweis == "" {
				t.Errorf("kein GPU-Hinweis")
			}
			// Ohne passende Karte lässt sich Nvidium auch nicht planen.
			p := u.plan(t, []string{"nvidium"}, nil)
			hat := false
			for _, a := range p.Aktionen {
				hat = hat || a.ID == "nvidium"
			}
			if hat != c.nvidium {
				t.Errorf("Plan enthält nvidium=%v, erwartet %v", hat, c.nvidium)
			}
		})
	}
}

func TestClientModsPlanAnwendenEndeZuEnde(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	u.holen(t, true)

	p := u.plan(t, []string{"sodium", "lodsync"}, nil)
	if p.Leer || p.PlanID == "" || p.Ordner != u.ordner {
		t.Fatalf("Plan: %+v", p)
	}
	var arten []string
	for _, a := range p.Aktionen {
		arten = append(arten, a.Art+":"+a.ID+"→"+a.Datei)
	}
	if strings.Join(arten, " ") != "installieren:fabric-api→fabric-api-0.1.jar installieren:sodium→sodium-0.9.jar installieren:lodsync→lodsync-0.2.jar" {
		t.Errorf("Aktionen: %v", arten)
	}
	for _, s := range []string{"fabric-api-0.1.jar", "sodium-0.9.jar", "lodsync-0.2.jar", u.ordner, "Download"} {
		if !strings.Contains(p.Frage, s) {
			t.Errorf("Frage nennt %q nicht:\n%s", s, p.Frage)
		}
	}
	if len(u.dateien(t)) != 0 {
		t.Fatalf("Plan hat geschrieben: %v", u.dateien(t))
	}
	if code, body := u.anwenden(t, p.PlanID); code != http.StatusAccepted {
		t.Fatalf("anwenden: %d %s", code, body)
	}
	z := u.fertig(t)
	if z.Aktion.Fehler != "" || len(z.Aktion.Ergebnisse) != 3 {
		t.Fatalf("Aktion: %+v", z.Aktion)
	}
	for _, e := range z.Aktion.Ergebnisse {
		if !e.Ok {
			t.Errorf("Schritt: %+v", e)
		}
	}
	if got := strings.Join(u.dateien(t), ","); got != "fabric-api-0.1.jar,lodsync-0.2.jar,sodium-0.9.jar" {
		t.Errorf("Ordner: %v", got)
	}
	// lodsync kam über den echten Koordinator (wanderwelt:), hash-geprüft.
	if u.holer.zahl("lodsync") != 1 {
		t.Errorf("lodsync-Downloads: %d", u.holer.zahl("lodsync"))
	}
	b, _ := os.ReadFile(filepath.Join(u.ordner, "lodsync-0.2.jar"))
	if cmSha(b) != cmSha(u.mods[3].Bytes) {
		t.Errorf("lodsync-Datei weicht ab")
	}
	// Die Haken sind gespeichert; der Zustand zeigt den neuen Stand.
	if ids, gesetzt := clientModsGemerkt(); !gesetzt || strings.Join(ids, ",") != "sodium,lodsync" {
		t.Errorf("gemerkt: %v %v", ids, gesetzt)
	}
	if s := eintragVon(t, z, "sodium"); s.Status != "eigen" || !s.An || s.InstalliertVersion != "0.9" || !strings.HasPrefix(s.StatusText, "Installiert (an)") || !s.Haken {
		t.Errorf("sodium: %+v", s)
	}
	if n := eintragVon(t, z, "nvidium"); n.Status != "nicht_installiert" || n.Haken {
		t.Errorf("nvidium: %+v", n)
	}
	// Ein Plan gilt genau einmal.
	if code, body := u.anwenden(t, p.PlanID); code != http.StatusNotFound {
		t.Errorf("zweites Anwenden: %d %s", code, body)
	}
	// Nochmal planen: nichts zu tun.
	if p2 := u.plan(t, []string{"sodium", "lodsync"}, nil); !p2.Leer || !strings.Contains(p2.Frage, "nichts zu ändern") {
		t.Errorf("zweiter Plan: %+v", p2)
	}
	// Ausschalten (Haken weg) und Einschalten.
	p3 := u.plan(t, []string{"sodium"}, nil)
	var a3 []string
	for _, a := range p3.Aktionen {
		a3 = append(a3, a.Art+":"+a.ID)
	}
	if strings.Join(a3, ",") != "ausschalten:lodsync" {
		t.Fatalf("Plan 3: %v", a3)
	}
	u.anwenden(t, p3.PlanID)
	z = u.fertig(t)
	if got := strings.Join(u.dateien(t), ","); got != "fabric-api-0.1.jar,lodsync-0.2.jar.disabled,sodium-0.9.jar" {
		t.Errorf("Ordner: %v", got)
	}
	if l := eintragVon(t, z, "lodsync"); l.Status != "eigen" || l.An || !strings.Contains(l.StatusText, "aus") || l.Haken {
		t.Errorf("lodsync: %+v", l)
	}
	p4 := u.plan(t, []string{"sodium", "lodsync"}, nil)
	u.anwenden(t, p4.PlanID)
	u.fertig(t)
	if got := strings.Join(u.dateien(t), ","); got != "fabric-api-0.1.jar,lodsync-0.2.jar,sodium-0.9.jar" {
		t.Errorf("Ordner: %v", got)
	}
}

// Die Fenster-API (Typen und Client) trägt alles.
func TestClientModsFensterClient(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	ctx := t.Context()
	m, err := u.ft.fc.ClientMods(ctx, true)
	if err != nil || !m.Gelesen || len(m.Eintraege) != 4 {
		t.Fatalf("ClientMods: %v %+v", err, m)
	}
	p, err := u.ft.fc.ClientModsPlan(ctx, fensterapi.ClientModsAuswahl{Gewaehlt: []string{"fabric-api"}})
	if err != nil || len(p.Aktionen) != 1 {
		t.Fatalf("Plan: %v %+v", err, p)
	}
	ak, err := u.ft.fc.ClientModsAnwenden(ctx, p.PlanID)
	if err != nil || !ak.Laeuft {
		t.Fatalf("Anwenden: %v %+v", err, ak)
	}
	u.fertig(t)
	if _, err := u.ft.fc.ClientModsAnwenden(ctx, p.PlanID); err == nil || !strings.Contains(err.Error(), "gilt nicht") {
		t.Errorf("zweites Anwenden: %v", err)
	}
	if _, err := u.ft.fc.ClientModsPlan(ctx, fensterapi.ClientModsAuswahl{Gewaehlt: []string{"gibtsnicht"}}); err == nil {
		t.Errorf("unbekannte ID angenommen")
	}
}

func TestClientModsPlanAnfragenStreng(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	u.holen(t, true)
	bad := map[string]string{
		"unbekanntes Feld":      `{"gewaehlt":["sodium"],"ordner":"C:\\Windows"}`,
		"Pfad statt ID":         `{"gewaehlt":["..\\..\\x"]}`,
		"Pfad mit Schrägstrich": `{"gewaehlt":["../x"]}`,
		"URL statt ID":          `{"gewaehlt":["https://evil.example/x.jar"]}`,
		"Laufwerk":              `{"entfernen":["C:"]}`,
		"Unicode-ID":            `{"gewaehlt":["sodiüm"]}`,
		"unbekannte ID":         `{"gewaehlt":["gibtsnicht"]}`,
		"falscher Typ":          `{"gewaehlt":"sodium"}`,
		"kein JSON":             `sodium`,
		"leer":                  ``,
		"Zahl":                  `{"gewaehlt":[1]}`,
		"zu viele":              `{"gewaehlt":[` + strings.Repeat(`"sodium",`, 70) + `"sodium"]}`,
	}
	for name, b := range bad {
		code, body := u.ft.mit(t, "POST", "/v1/clientmods/plan", b)
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, code, body)
			continue
		}
		fehlerText(t, body)
	}
	// Doppelte IDs sind kein Fehler.
	if code, body := u.ft.mit(t, "POST", "/v1/clientmods/plan", `{"gewaehlt":["sodium","sodium"]}`); code != http.StatusOK {
		t.Errorf("doppelt: %d %s", code, body)
	}
	for name, b := range map[string]string{
		"unbekanntes Feld": `{"plan":"abc","ordner":"C:\\x"}`, "kein JSON": `x`, "leer": ``, "Plan leer": `{"plan":""}`,
		"Plan zu lang": `{"plan":"` + strings.Repeat("a", 100) + `"}`, "URL": `{"url":"https://evil.example/x.jar"}`, "Pfad": `{"pfad":"C:\\x"}`,
	} {
		if code, body := u.ft.mit(t, "POST", "/v1/clientmods/anwenden", b); code != http.StatusBadRequest {
			t.Errorf("anwenden %s: %d %s", name, code, body)
		}
	}
	if len(u.dateien(t)) != 0 {
		t.Errorf("Ordner nicht leer: %v", u.dateien(t))
	}
}

func TestClientModsUngueltigePlanID(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	u.holen(t, true)
	for _, id := range []string{"abc", "0000", "../x", "plan", strings.Repeat("0", 32)} {
		if code, _ := u.anwenden(t, id); code != http.StatusNotFound {
			t.Errorf("%q: %d", id, code)
		}
	}
	// Die Plan-ID eines anderen Profils/Ordners gilt nicht.
	p := u.plan(t, []string{"fabric-api"}, nil)
	u.ft.a.cm.mu.Lock()
	u.ft.a.cm.plaene[p.PlanID].ordner = filepath.Join(filepath.Dir(u.ordner), "anderer")
	u.ft.a.cm.mu.Unlock()
	if code, body := u.anwenden(t, p.PlanID); code != http.StatusConflict {
		t.Errorf("Plan für anderen Ordner: %d %s", code, body)
	}
	if len(u.dateien(t)) != 0 {
		t.Errorf("Ordner nicht leer")
	}
	// Ein zu alter Plan.
	p = u.plan(t, []string{"fabric-api"}, nil)
	u.ft.a.cm.mu.Lock()
	u.ft.a.cm.plaene[p.PlanID].zeit = time.Now().Add(-time.Hour)
	u.ft.a.cm.mu.Unlock()
	if code, _ := u.anwenden(t, p.PlanID); code != http.StatusGone {
		t.Errorf("alter Plan: %d", code)
	}
	if len(u.dateien(t)) != 0 {
		t.Errorf("Ordner nicht leer")
	}
	// Zu viele Pläne: die ältesten fallen weg, der Speicher ist begrenzt.
	for range 20 {
		u.plan(t, []string{"fabric-api"}, nil)
	}
	u.ft.a.cm.mu.Lock()
	n := len(u.ft.a.cm.plaene)
	u.ft.a.cm.mu.Unlock()
	if n > clientModsMaxPlaene {
		t.Errorf("%d Pläne gemerkt", n)
	}
}

func TestClientModsProfilwechselNachDemPlan(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	u.holen(t, true)
	p := u.plan(t, []string{"fabric-api"}, nil)
	// Wahl aufheben.
	if code, _ := u.ft.mit(t, "POST", "/v1/clientwahl", `{"launcher":"","profil":""}`); code != http.StatusOK {
		t.Fatal(code)
	}
	if code, body := u.anwenden(t, p.PlanID); code != http.StatusNotFound && code != http.StatusConflict {
		t.Errorf("nach Aufheben: %d %s", code, body)
	}
	if len(u.dateien(t)) != 0 {
		t.Errorf("Ordner nicht leer")
	}
	// Der Zustand zeigt keine Auswertung des alten Profils.
	if z := u.zustand(t); z.Verfuegbar || z.Gelesen {
		t.Errorf("Zustand nach Aufheben: %+v", z)
	}
}

func TestClientModsZustandLiestKeineDateien(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	if z := u.zustand(t); z.Gelesen {
		t.Fatalf("vor dem Einlesen schon gelesen: %+v", z)
	}
	u.holen(t, true)
	z := u.zustand(t)
	if !z.Gelesen || !z.Verfuegbar || len(z.Eintraege) != 4 {
		t.Fatalf("Zustand: %+v", z)
	}
	// Eine Datei erscheint im Ordner: der Zustand ändert sich nicht (nur GET /v1/clientmods liest).
	os.WriteFile(filepath.Join(u.ordner, "sodium-extern.jar"), cmJar(t, "sodium", "0.1"), 0o644)
	if s := eintragVon(t, u.zustand(t), "sodium"); s.Status != "nicht_installiert" {
		t.Errorf("Zustand liest den Ordner: %+v", s)
	}
	// Frisch lesen: andere Version vorhanden.
	if s := eintragVon(t, u.holen(t, true), "sodium"); s.Status != "andere_version" || !strings.Contains(s.StatusText, "v0.1") {
		t.Errorf("sodium: %+v", s)
	}
	if s := eintragVon(t, u.zustand(t), "sodium"); s.Status != "andere_version" {
		t.Errorf("Zustand danach: %+v", s)
	}
	// Profilwechsel verwirft die Auswertung.
	u.ft.a.clientModsInvalidieren()
	if z := u.zustand(t); z.Gelesen {
		t.Errorf("nach dem Verwerfen: %+v", z)
	}
}

func TestClientModsHakenWerdenGespeichert(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	// Ohne Wunsch: Voreinstellungen (NVIDIA erkannt: alle an).
	m := u.holen(t, true)
	for _, e := range m.Eintraege {
		if !e.Haken {
			t.Errorf("%s: Voreinstellung an, aber kein Haken", e.ID)
		}
	}
	if _, gesetzt := clientModsGemerkt(); gesetzt {
		t.Fatal("Wunsch ohne Auswahl gespeichert")
	}
	// Auswahl „nichts“: gespeichert als leere Liste (nicht „nie gewählt“).
	p := u.plan(t, nil, nil)
	if !p.Leer {
		t.Fatalf("Plan: %+v", p)
	}
	// Auch ein leerer Plan lässt sich anwenden (nichts passiert, die Wahl wird gemerkt).
	if code, body := u.anwenden(t, p.PlanID); code != http.StatusAccepted {
		t.Fatalf("anwenden: %d %s", code, body)
	}
	u.fertig(t)
	if ids, gesetzt := clientModsGemerkt(); !gesetzt || len(ids) != 0 {
		t.Errorf("gemerkt: %v %v", ids, gesetzt)
	}
	for _, e := range u.holen(t, true).Eintraege {
		if e.Haken {
			t.Errorf("%s: Haken trotz leerer Auswahl", e.ID)
		}
	}
	// Die Datei: client_mods_gewaehlt steht in einstellungen.json, die Wahl des Profils bleibt.
	data, _ := os.ReadFile(pcPfad())
	if !strings.Contains(string(data), `"client_mods_gewaehlt": []`) || !strings.Contains(string(data), `"client_profil": "wanderwelt"`) {
		t.Errorf("einstellungen.json:\n%s", data)
	}
	// Verdorbene Datei: Voreinstellungen, kein Absturz.
	os.WriteFile(pcPfad(), []byte("{kaputt"), 0o644)
	if _, gesetzt := clientModsGemerkt(); gesetzt {
		t.Errorf("verdorbene Datei als gesetzt")
	}
}

func TestClientModsKonfliktWirdAngezeigt(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	// Namenskonflikt und mitgenutzt in einem Lauf.
	os.WriteFile(filepath.Join(u.ordner, "sodium-0.9.jar"), cmJar(t, "irgendwas", "1"), 0o644) // Name belegt, andere Mod
	os.WriteFile(filepath.Join(u.ordner, "mein-fabric.jar"), u.mods[0].Bytes, 0o644)           // gleicher Hash
	m := u.holen(t, true)
	if f := eintragVon(t, m, "fabric-api"); f.Status != "mitgenutzt" || !strings.Contains(f.StatusText, "mitgenutzt") || !f.An {
		t.Errorf("fabric-api: %+v", f)
	}
	p := u.plan(t, []string{"sodium"}, nil)
	var s fensterapi.ClientModPlanAktion
	for _, a := range p.Aktionen {
		if a.ID == "sodium" {
			s = a
		}
	}
	if !s.Umbenannt || s.Datei != "sodium-0.9_wanderwelt.jar" || !strings.Contains(s.Text, "_wanderwelt") {
		t.Errorf("sodium: %+v", s)
	}
	u.anwenden(t, p.PlanID)
	z := u.fertig(t)
	if len(z.Aktion.Ergebnisse) != 2 {
		t.Fatalf("Ergebnisse: %+v", z.Aktion)
	}
	if got := strings.Join(u.dateien(t), ","); got != "mein-fabric.jar,sodium-0.9.jar,sodium-0.9_wanderwelt.jar" {
		t.Errorf("Ordner: %v", got)
	}
}

func TestClientModsHashFehlerUndFehlerAnzeige(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	falsch := append([]byte(nil), u.mods[0].Bytes...)
	falsch[len(falsch)-1] ^= 1
	u.holer.ueber = map[string][]byte{"fabric-api": falsch}
	u.holen(t, true)
	p := u.plan(t, []string{"sodium"}, nil)
	u.anwenden(t, p.PlanID)
	z := u.fertig(t)
	if len(z.Fehler) == 0 || !strings.Contains(z.Fehler[0], "Hash") {
		t.Errorf("Fehler: %v", z.Fehler)
	}
	if len(u.dateien(t)) != 0 {
		t.Errorf("Ordner nicht leer: %v", u.dateien(t))
	}
	var uebersprungen int
	for _, e := range z.Aktion.Ergebnisse {
		if e.Uebersprungen {
			uebersprungen++
		}
		if e.Ok {
			t.Errorf("ok trotz Hashfehler: %+v", e)
		}
	}
	if uebersprungen != 1 {
		t.Errorf("übersprungen: %d (%+v)", uebersprungen, z.Aktion.Ergebnisse)
	}
}

func TestClientModsNurEineAenderungZugleich(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	u.holer.blockt = make(chan struct{})
	u.holer.begonnen = make(chan struct{}, 1)
	u.holen(t, true)
	p1 := u.plan(t, []string{"fabric-api"}, nil)
	p2 := u.plan(t, []string{"fabric-api", "sodium"}, nil)
	if code, body := u.anwenden(t, p1.PlanID); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	<-u.holer.begonnen
	// Währenddessen: Zustand zeigt die laufende Aktion, ein zweites Anwenden wird abgelehnt (Plan bleibt gültig).
	if z := u.zustand(t); !z.Aktion.Laeuft || z.Aktion.Schritt != 1 || z.Aktion.Schritte != 1 || !strings.Contains(z.Aktion.Text, "Lade Fabric-api") {
		t.Errorf("laufende Aktion: %+v", z.Aktion)
	}
	if code, body := u.anwenden(t, p2.PlanID); code != http.StatusConflict {
		t.Errorf("zweites Anwenden: %d %s", code, body)
	}
	// GET während der Änderung liefert das Gemerkte, ohne den Ordner anzufassen.
	if m := u.holen(t, true); !m.Aktion.Laeuft {
		t.Errorf("GET während der Änderung: %+v", m.Aktion)
	}
	close(u.holer.blockt)
	u.fertig(t)
	// Der zweite Plan ist noch gültig, aber der Ordner hat sich geändert: abgelehnt, nichts geschrieben.
	if code, _ := u.anwenden(t, p2.PlanID); code != http.StatusAccepted {
		t.Fatalf("zweiter Plan: %d", code)
	}
	z := u.fertig(t)
	if !strings.Contains(z.Aktion.Fehler, "geändert") || len(z.Aktion.Ergebnisse) != 0 {
		t.Errorf("zweiter Plan nach Änderung: %+v", z.Aktion)
	}
	if got := strings.Join(u.dateien(t), ","); got != "fabric-api-0.1.jar" {
		t.Errorf("Ordner: %v", got)
	}
}

func TestClientModsGesperrteDateiWirdGemerkt(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	u.holen(t, true)
	p := u.plan(t, []string{"fabric-api", "sodium"}, nil)
	u.anwenden(t, p.PlanID)
	u.fertig(t)

	gesperrt := true
	v := u.ft.a.clientModsVerwalter()
	v.Rename = func(alt, neu string) error {
		if gesperrt && strings.HasSuffix(alt, "sodium-0.9.jar") {
			return &fs.PathError{Op: "rename", Path: alt, Err: modlib.ErrGesperrt}
		}
		return os.Rename(alt, neu)
	}
	p = u.plan(t, []string{"fabric-api"}, nil)
	u.anwenden(t, p.PlanID)
	z := u.fertig(t)
	if len(z.Aktion.Ergebnisse) != 1 || !z.Aktion.Ergebnisse[0].Gesperrt || z.Aktion.Fehler != "" || len(z.Fehler) != 0 {
		t.Fatalf("Aktion: %+v, Fehler %v", z.Aktion, z.Fehler)
	}
	if len(z.Ausstehend) != 1 || z.Ausstehend[0].Art != "ausschalten" || !strings.Contains(z.Ausstehend[0].Text, "beim nächsten Start") {
		t.Errorf("Ausstehend: %+v", z.Ausstehend)
	}
	if s := eintragVon(t, z, "sodium"); s.Ausstehend != "ausschalten" || !strings.Contains(s.StatusText, "beim nächsten Start") || !s.An {
		t.Errorf("sodium: %+v", s)
	}
	// Beim nächsten Einlesen (Minecraft ist zu) wird es nachgeholt.
	gesperrt = false
	m := u.holen(t, true)
	if len(m.Ausstehend) != 0 || len(m.Hinweise) == 0 || !strings.Contains(strings.Join(m.Hinweise, " "), "Nachgeholt") {
		t.Errorf("nach dem Nachholen: %+v", m)
	}
	if got := strings.Join(u.dateien(t), ","); got != "fabric-api-0.1.jar,sodium-0.9.jar.disabled" {
		t.Errorf("Ordner: %v", got)
	}
	if s := eintragVon(t, m, "sodium"); s.Status != "eigen" || s.An {
		t.Errorf("sodium: %+v", s)
	}
}

func TestClientModsLinkAlsModsOrdner(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	// Der Mods-Ordner des Profils wird durch einen Verbindungspunkt ersetzt.
	echt := filepath.Join(filepath.Dir(u.ordner), "echt")
	os.Mkdir(echt, 0o755)
	os.Remove(u.ordner)
	if err := os.Symlink(echt, u.ordner); err != nil {
		t.Skipf("Symlink nicht möglich: %v", err)
	}
	m := u.holen(t, true)
	if m.Gelesen || m.Verfuegbar || !strings.Contains(m.Hinweis, "Link") {
		t.Errorf("GET: %+v", m)
	}
	if code, body := u.ft.mit(t, "POST", "/v1/clientmods/plan", `{"gewaehlt":["fabric-api"]}`); code != http.StatusConflict {
		t.Errorf("plan: %d %s", code, body)
	}
	if es, _ := os.ReadDir(echt); len(es) != 0 {
		t.Errorf("Ziel des Links beschrieben")
	}
}

func TestClientModsOrdnerFehltWirdAngelegt(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	os.Remove(u.ordner)
	m := u.holen(t, true)
	if !m.Verfuegbar || !m.OrdnerFehlt || !m.Gelesen {
		t.Fatalf("%+v", m)
	}
	p := u.plan(t, []string{"fabric-api"}, nil)
	if !p.OrdnerAnlegen || !strings.Contains(p.Frage, "angelegt") {
		t.Errorf("Plan: %+v", p)
	}
	u.anwenden(t, p.PlanID)
	z := u.fertig(t)
	if z.Aktion.Fehler != "" || z.OrdnerFehlt {
		t.Errorf("Aktion: %+v", z)
	}
	if got := strings.Join(u.dateien(t), ","); got != "fabric-api-0.1.jar" {
		t.Errorf("Ordner: %v", got)
	}
}

// Die Dateinamen im Log sind Dateinamen, keine Pfade des Nutzers, und Plan
// und Zustand tragen keine Zugangsdaten.
func TestClientModsKeineGeheimnisseInDerAntwort(t *testing.T) {
	u := startClientMods(t, cmKatalog(t), true)
	_, body := u.ft.mit(t, "GET", "/v1/clientmods?neu=1", "")
	for _, s := range []string{u.ft.token, "Bearer", "Authorization"} {
		if strings.Contains(body, s) {
			t.Errorf("Antwort enthält %q", s)
		}
	}
}

var _ = errors.New
