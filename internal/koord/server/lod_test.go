package server_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/lod"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/store"
)

// lodQuelle ist ein fester Speicher mit einer Oberwelt-Region r.0.0.mca (ein
// Chunk auf Platz 3, Zeitstempel 77) für die Endpunkt-Tests.
type lodQuelle struct {
	blobs map[string][]byte
	file  api.FileEntry
	data  []byte // Daten des Chunks
}

func newLodQuelle() *lodQuelle {
	data := []byte("chunk-daten-unveraendert")
	b := make([]byte, 3*4096)
	binary.BigEndian.PutUint32(b[4*3:], 2<<8|1)
	binary.BigEndian.PutUint32(b[4096+4*3:], 77)
	binary.BigEndian.PutUint32(b[8192:], uint32(1+len(data)))
	b[8192+4] = 2
	copy(b[8192+5:], data)
	sum := sha256.Sum256(b)
	sha := hex.EncodeToString(sum[:])
	return &lodQuelle{
		blobs: map[string][]byte{sha: b},
		file:  api.FileEntry{Path: "dimensions/minecraft/overworld/region/r.0.0.mca", Size: int64(len(b)), SHA256: sha},
		data:  data,
	}
}

func (q *lodQuelle) OpenBlob(sha string) (io.ReadSeekCloser, int64, error) {
	b, ok := q.blobs[sha]
	if !ok {
		return nil, 0, fmt.Errorf("%w: Blob %s", store.ErrNotFound, sha)
	}
	return lodBlob{bytes.NewReader(b)}, int64(len(b)), nil
}

type lodBlob struct{ *bytes.Reader }

func (lodBlob) Close() error { return nil }

func (q *lodQuelle) HeadRefOf(string) (string, int64) { return "sw1", 3 }

func (q *lodQuelle) HeadGenOf(string) (string, *api.Generation, error) {
	return "sw1", &api.Generation{Number: 3, MinecraftVersion: "26.2", Files: []api.FileEntry{q.file}}, nil
}

func newLodEnv(t *testing.T, withLod bool) (*restoreEnv, string, *lodQuelle) {
	t.Helper()
	e := newRestoreEnv(t)
	cache := filepath.Join(t.TempDir(), "lod-cache")
	q := newLodQuelle()
	if withLod {
		d, err := lod.Neu(lod.Optionen{Verzeichnis: cache, Quelle: q})
		if err != nil {
			t.Fatal(err)
		}
		e.srv.UseLod(d)
	}
	e.seed(1) // legt die Welt w1 an
	return e, cache, q
}

func cacheFiles(t *testing.T, dir string) int {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return len(ents)
}

var lodPaths = []string{"/v1/lod/stand", "/v1/lod/region/0/0", "/v1/lod/region/0/0?since=10"}

// Ohne Identität 401, Nicht-Mitglied 403, und beides erreicht nie den Cache;
// ein Mitglied bekommt die Daten.
func TestLodNurMitglieder(t *testing.T) {
	e, cache, q := newLodEnv(t, true)
	for _, p := range lodPaths {
		if code, _, body := e.get(nobody, p); code != http.StatusUnauthorized || bytes.Contains(body, q.data) {
			t.Errorf("ohne Identität %s: %d", p, code)
		}
		if code, _, body := e.get(stranger, p); code != http.StatusForbidden || bytes.Contains(body, q.data) {
			t.Errorf("Nicht-Mitglied %s: %d", p, code)
		}
	}
	if n := cacheFiles(t, cache); n != 0 {
		t.Fatalf("abgewiesene Anfragen haben den Cache beschrieben: %d Dateien", n)
	}
	for _, p := range lodPaths[1:] {
		code, h, body := e.get(userB, p)
		if code != 200 || !bytes.Contains(body, q.data) || h.Get("X-Lod-Generation") != "3" {
			t.Errorf("Mitglied %s: %d %v", p, code, h)
		}
	}
	if code, _, body := e.get(userB, "/v1/lod/region/0/0?since=77"); code != 200 || len(body) != 0 {
		t.Errorf("since=77 (nichts Neueres): %d, %d Bytes", code, len(body))
	}
	code, _, body := e.get(userA, "/v1/lod/stand")
	var st struct {
		Generation int64  `json:"generation"`
		MC         string `json:"mc_version"`
		Regionen   []struct {
			X, Z   int
			Tag    string
			Chunks int
		} `json:"regionen"`
	}
	if code != 200 || json.Unmarshal(body, &st) != nil || st.Generation != 3 || st.MC != "26.2" || len(st.Regionen) != 1 || st.Regionen[0].Chunks != 1 || st.Regionen[0].Tag != q.file.SHA256 {
		t.Fatalf("Stand: %d %s", code, body)
	}
}

func TestLodOhneDienstAntwortet404(t *testing.T) {
	e, _, _ := newLodEnv(t, false)
	for _, p := range lodPaths {
		if code, _, _ := e.get(userB, p); code != http.StatusNotFound {
			t.Errorf("%s ohne Dienst: %d, erwartet 404", p, code)
		}
	}
}

func TestLodWeltUndEingaben(t *testing.T) {
	e, _, _ := newLodEnv(t, true)
	for _, c := range []struct {
		p    string
		code int
	}{
		{"/v1/lod/stand?welt=w1", 200},
		{"/v1/lod/stand?welt=w9", 404},
		{"/v1/lod/stand?welt=", 400},
		{"/v1/lod/stand?welt=w1&welt=w2", 400},
		{"/v1/lod/region/0/0?welt=w1", 200},
		{"/v1/lod/region/0/0?welt=..", 404},
		{"/v1/lod/region/0/1", 404},
		{"/v1/lod/region/00/0", 400},
		{"/v1/lod/region/x/0", 400},
		{"/v1/lod/region/0/0?since=-5", 400},
	} {
		if code, _, _ := e.get(userB, c.p); code != c.code {
			t.Errorf("%s: %d, erwartet %d", c.p, code, c.code)
		}
	}
}
