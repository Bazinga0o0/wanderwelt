// Command lodtest-harness ist ein TESTWERKZEUG (nicht Teil des Releases, nicht
// in .goreleaser/Makefile): Es führt den echten Koordinator-Handler
// (server.Server mit angehängtem lod.Dienst) auf einem echten Content-Store
// aus und stellt ihn auf 127.0.0.1 bereit, damit die lodsync-Mod gegen den
// echten Dienst getestet werden kann.
//
// Davor steht ein dünner Adapter, der `Authorization: Bearer <token>` in die
// Identität übersetzt, die der Koordinator von tunneld erwartet
// (X-Tunnel-Account-Email, X-Tunnel-Account-Id). Das entspricht dem späteren
// lokalen Weiterleiter im Starter, der die Mod-Anfragen mit der Anmeldung des
// Spielers weiterreicht. Der Koordinator läuft im Modus „tunneld“ (nicht dev):
// Header zählen nur über Loopback, die Konto-ID ist Pflicht, Nicht-Mitglieder
// bekommen 403.
//
// Der Store wird aus den Region-Dateien eines Ordners aufgebaut (nur gelesen).
// Regionen werden als segmentierte Rezepte (WWR1) abgelegt, soweit sie
// zerlegbar sind. Auf einem zweiten Port (Steuerung) lassen sich neue
// Generationen aus einem anderen Ordner einreichen:
//
//	POST /ctl/commit?quelle=<ordner>[&level=<datei>][&modus=normal|neuewelt][&segmentiert=0]
//	POST /ctl/restore?gen=<n>
//	GET  /ctl/stats
//
// Start (Beispiel):
//
//	go run ./cmd/lodtest-harness -dir <leer> -quelle <ordner mit r.X.Z.mca> -level <level.dat>
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/config"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/karte"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/lease"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/lod"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/server"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/store"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/worldsync"
)

type konto struct {
	email string
	id    int64
	token string
}

type fakePortHolder struct{}

func (fakePortHolder) Set(context.Context, int, int64) error { return nil }
func (fakePortHolder) Clear(context.Context, int) error      { return nil }

type fakeUUIDs struct{}

func (fakeUUIDs) UUID(_ context.Context, name string) (string, error) {
	sum := sha256.Sum256([]byte(name))
	h := hex.EncodeToString(sum[:16])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32], nil
}

type harness struct {
	st  *store.Store
	srv *server.Server
	lod *lod.Dienst
	mc  string

	mu sync.Mutex // ordnet Commits
}

func main() {
	dir := flag.String("dir", "", "Arbeitsordner (leer anlegen; Store, Cache und Zustand liegen darin)")
	quelle := flag.String("quelle", "", "Ordner mit r.X.Z.mca der ersten Generation (nur gelesen)")
	levelPath := flag.String("level", "", "level.dat der ersten Generation (optional)")
	port := flag.Int("port", 8780, "Port des Adapters (nur 127.0.0.1)")
	ctlPort := flag.Int("ctl", 8781, "Port der Steuerung (nur 127.0.0.1)")
	mc := flag.String("mc", "26.2", "Minecraft-Version des Standes")
	mcAdresse := flag.String("adresse", "127.0.0.1:25599", "minecraft_address der Gruppe (für den Weiterleiter des Starters)")
	segmentiert := flag.Bool("segmentiert", true, "Regionen als WWR1-Rezepte ablegen (sonst ganze Blobs)")
	anzKonten := flag.Int("konten", 3, "Zahl der Testkonten (Token testtoken-1 ...), dazu 'gast' (Nicht-Mitglied)")
	maxGesamt := flag.Int("max-gesamt", 0, "lod: gleichzeitige Antworten gesamt (0: Standard 8)")
	maxKonto := flag.Int("max-konto", 0, "lod: gleichzeitige Antworten je Konto (0: Standard 3)")
	cacheMax := flag.Int64("cache-max", 0, "lod: Cache-Obergrenze in Bytes (0: Standard)")
	weiter := flag.Bool("weiter", false, "vorhandenen Store im -dir weiterverwenden (keine erste Generation einreichen)")
	flag.Parse()
	if *dir == "" || (*quelle == "" && !*weiter) {
		fmt.Fprintln(os.Stderr, "lodtest-harness: -dir und -quelle (oder -weiter) sind Pflicht")
		os.Exit(2)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		fatal(err)
	}

	var konten []konto
	cfg := &config.Config{
		DataDir:          *dir,
		MinecraftAddress: *mcAdresse,
		StorageBudget:    8 << 30,
		SnapshotInterval: 5 * time.Minute,
	}
	for i := 1; i <= *anzKonten; i++ {
		k := konto{email: fmt.Sprintf("test%d@lodtest.invalid", i), id: int64(1000 + i), token: fmt.Sprintf("testtoken-%d", i)}
		konten = append(konten, k)
		cfg.Members = append(cfg.Members, config.Member{Email: k.email, Minecraft: fmt.Sprintf("Test%d", i), Admin: i == 1})
	}
	konten = append(konten, konto{email: "gast@lodtest.invalid", id: 2000, token: "gast-token"}) // kein Mitglied
	manifest := filepath.Join(*dir, "manifest.yaml")
	if err := os.WriteFile(manifest, []byte("minecraft_version: \""+*mc+"\"\n"), 0o644); err != nil {
		fatal(err)
	}
	cfg.ManifestFile = manifest
	cfg.PortHolder.Port = 25599
	// cfg.Auth.Mode bleibt leer = tunneld (nicht dev): Header nur über Loopback, Konto-ID Pflicht.

	lm, err := lease.New(filepath.Join(*dir, "lease.json"), server.SystemClock{})
	if err != nil {
		fatal(err)
	}
	st, err := store.Open(filepath.Join(*dir, "store"), cfg.StorageBudget)
	if err != nil {
		fatal(err)
	}
	srv := server.New(cfg, lm, st, fakePortHolder{}, fakeUUIDs{})
	d, err := lod.Neu(lod.Optionen{
		Verzeichnis: filepath.Join(*dir, "lod-cache"), Quelle: st, Gesperrt: srv.InWartung,
		MaxBytes: *cacheMax, MaxGesamt: *maxGesamt, MaxJeKonto: *maxKonto,
	})
	if err != nil {
		fatal(err)
	}
	srv.UseLod(d)
	h := &harness{st: st, srv: srv, lod: d, mc: *mc}

	if _, n := st.HeadRef(); !*weiter || n < 1 {
		if err := h.commit(*quelle, *levelPath, "normal", *segmentiert); err != nil {
			fatal(err)
		}
	}

	byToken := map[string]konto{}
	for _, k := range konten {
		byToken[k.token] = k
	}
	adapter := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Eigene Identitäts-Header des Clients nie durchlassen.
		r.Header.Del("X-Tunnel-Account-Email")
		r.Header.Del("X-Tunnel-Account-Id")
		tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		k, known := byToken[tok]
		if !ok || !known {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":"Anmeldung fehlt oder ungültig"}`)
			return
		}
		r.Header.Del("Authorization")
		r.Header.Set("X-Tunnel-Account-Email", k.email)
		r.Header.Set("X-Tunnel-Account-Id", strconv.FormatInt(k.id, 10))
		srv.ServeHTTP(w, r)
	})

	go func() {
		ctl := http.NewServeMux()
		ctl.HandleFunc("POST /ctl/commit", func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			err := h.commit(q.Get("quelle"), q.Get("level"), cmpOr(q.Get("modus"), "normal"), q.Get("segmentiert") != "0")
			reply(w, err)
		})
		ctl.HandleFunc("POST /ctl/restore", func(w http.ResponseWriter, r *http.Request) {
			n, _ := strconv.ParseInt(r.URL.Query().Get("gen"), 10, 64)
			reply(w, h.restore(n))
		})
		ctl.HandleFunc("GET /ctl/stats", func(w http.ResponseWriter, r *http.Request) {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			wid, n := st.HeadRef()
			files, bytesC := d.Belegung()
			json.NewEncoder(w).Encode(map[string]any{
				"pid": os.Getpid(), "welt": wid, "generation": n,
				"cache_dateien": files, "cache_bytes": bytesC,
				"heap_alloc": ms.HeapAlloc, "heap_sys": ms.HeapSys, "sys": ms.Sys, "gc": ms.NumGC,
			})
		})
		fatal(http.ListenAndServe(net.JoinHostPort("127.0.0.1", strconv.Itoa(*ctlPort)), ctl))
	}()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(*port))
	log.Info("lodtest-harness bereit", "adapter", addr, "ctl", *ctlPort, "pid", os.Getpid(),
		"tokens", "testtoken-1..."+strconv.Itoa(*anzKonten), "gast", "gast-token")
	fatal((&http.Server{Addr: addr, Handler: adapter}).ListenAndServe())
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func reply(w http.ResponseWriter, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fmt.Fprintln(w, "ok")
}

func fatal(err error) {
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "lodtest-harness:", err)
		os.Exit(1)
	}
}

func shaHex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func (h *harness) putBlob(data []byte) (string, error) {
	sha := shaHex(data)
	_, err := h.st.PutBlobPart(sha, 0, int64(len(data)), bytes.NewReader(data))
	return sha, err
}

// commit reicht eine Generation aus dem Ordner quelle ein (alle r.X.Z.mca,
// auch leere/kaputte: sie werden als ganze Blobs abgelegt, so wie ein Host sie
// einreichen würde).
func (h *harness) commit(quelle, levelPath, modus string, segmentiert bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	ents, err := os.ReadDir(quelle)
	if err != nil {
		return err
	}
	var files []api.FileEntry
	var nSeg, nGanz, nBytes int
	for _, e := range ents {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "r.") || !strings.HasSuffix(e.Name(), ".mca") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(quelle, e.Name()))
		if err != nil {
			return err
		}
		nBytes += len(data)
		path := karte.RegionPrefix + e.Name()
		if segmentiert {
			if segs, parts, ok := worldsync.SplitRegion(data); ok && len(segs) >= 2 {
				apiSegs := make([]api.Segment, len(segs))
				for i, s := range segs {
					if _, err := h.putBlob(parts[i]); err != nil {
						return err
					}
					apiSegs[i] = api.Segment{SHA256: s.SHA256, Size: s.Size}
				}
				rec, err := api.EncodeRecipe(apiSegs)
				if err != nil {
					return err
				}
				rsha, err := h.putBlob(rec)
				if err != nil {
					return err
				}
				files = append(files, api.FileEntry{Path: path, Size: int64(len(data)), SHA256: shaHex(data), Recipe: rsha})
				nSeg++
				continue
			}
		}
		sha, err := h.putBlob(data)
		if err != nil {
			return err
		}
		files = append(files, api.FileEntry{Path: path, Size: int64(len(data)), SHA256: sha})
		nGanz++
	}
	if levelPath != "" {
		data, err := os.ReadFile(levelPath)
		if err != nil {
			return err
		}
		sha, err := h.putBlob(data)
		if err != nil {
			return err
		}
		files = append(files, api.FileEntry{Path: "level.dat", Size: int64(len(data)), SHA256: sha})
	}
	slices.SortFunc(files, func(a, b api.FileEntry) int { return strings.Compare(a.Path, b.Path) })
	wid, n := h.st.HeadRef()
	req := api.CommitRequest{MachineID: "lodtest", BaseWorldID: wid, BaseGeneration: n, NewWorld: modus == "neuewelt",
		MinecraftVersion: h.mc, Files: files, Players: []string{"Test1"}}
	g, err := h.st.Commit(req, api.HostInfo{Email: "test1@lodtest.invalid", MachineID: "lodtest"}, time.Now())
	if err != nil {
		return err
	}
	slog.Info("Harness: Generation eingereicht", "welt", g.WorldID, "generation", g.Number, "modus", modus,
		"regionen_segmentiert", nSeg, "regionen_ganz", nGanz, "region_bytes", nBytes, "dateien", len(files))
	return nil
}

func (h *harness) restore(n int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	wid, _ := h.st.HeadRef()
	g, err := h.st.Restore(api.GenRef{WorldID: wid, Number: n}, api.HostInfo{Email: "test1@lodtest.invalid", MachineID: "lodtest"}, time.Now())
	if err != nil {
		return err
	}
	slog.Info("Harness: Stand zurückgeholt", "von", n, "neue_generation", g.Number)
	return nil
}
