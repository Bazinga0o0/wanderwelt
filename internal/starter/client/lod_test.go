package client

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

// Lod reicht nur GET/HEAD auf die LOD-Endpunkte durch, mit der Anmeldung des
// Clients; alles andere scheitert, ohne dass eine Anfrage hinausgeht.
func TestLodNurLodEndpunkte(t *testing.T) {
	var mu sync.Mutex
	var seen []*http.Request
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Clone(r.Context()))
		mu.Unlock()
		w.WriteHeader(http.StatusTeapot)
		io.WriteString(w, `{"error":"x"}`)
	}))
	defer ts.Close()
	c := New(&group.Group{Coordinator: ts.URL, Token: "tok-123", DevIdentityEmail: "a@example.org"})

	for _, pfad := range []string{"/v1/me", "/v1/status", "/v1/lod", "/v1/lod/", "/v1/lod/standx", "/v1/lod/stand/", "/v1/lod/region", "/v1/lod/regionx/1/2", "/v1/artifacts/x", "", "v1/lod/stand", "/../v1/me"} {
		resp, err := c.Lod(t.Context(), http.MethodGet, pfad, nil)
		if !errors.Is(err, ErrLodPfad) || resp != nil {
			t.Errorf("Pfad %q: %v (Antwort %v), erwartet ErrLodPfad", pfad, err, resp)
		}
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, "", "get"} {
		if resp, err := c.Lod(t.Context(), m, "/v1/lod/stand", nil); !errors.Is(err, ErrLodPfad) || resp != nil {
			t.Errorf("Methode %q: %v", m, err)
		}
	}
	mu.Lock()
	n := len(seen)
	mu.Unlock()
	if n != 0 {
		t.Fatalf("%d Anfragen gingen hinaus", n)
	}

	// Erlaubt: Status und Fehler kommen roh zurück (kein *StatusError).
	resp, err := c.Lod(t.Context(), http.MethodGet, "/v1/lod/region/-1/2", url.Values{"since": {"5"}, "welt": {"w2"}})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusTeapot || string(body) != `{"error":"x"}` {
		t.Fatalf("Antwort roh erwartet: %d %q", resp.StatusCode, body)
	}
	if _, err := c.Lod(t.Context(), http.MethodHead, "/v1/lod/stand", nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 {
		t.Fatalf("%d Anfragen", len(seen))
	}
	r := seen[0]
	if r.Method != http.MethodGet || r.URL.Path != "/v1/lod/region/-1/2" || r.URL.Query().Get("since") != "5" || r.URL.Query().Get("welt") != "w2" {
		t.Errorf("Anfrage: %s %s", r.Method, r.URL)
	}
	if r.Header.Get("Authorization") != "Bearer tok-123" || r.Header.Get("X-Tunnel-Account-Email") != "a@example.org" {
		t.Errorf("Anmeldung fehlt: %v", r.Header)
	}
	if r.Header.Get("Accept-Encoding") != "identity" {
		t.Errorf("Accept-Encoding %q", r.Header.Get("Accept-Encoding"))
	}
	if seen[1].Method != http.MethodHead {
		t.Errorf("HEAD wurde %s", seen[1].Method)
	}
}

// Eine Umleitung wird nie verfolgt (die Anmeldung geht nicht woandershin).
func TestLodFolgtKeinerUmleitung(t *testing.T) {
	ziel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Umleitung verfolgt, Authorization=%q", r.Header.Get("Authorization"))
	}))
	defer ziel.Close()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, ziel.URL+"/x", http.StatusFound)
	}))
	defer ts.Close()
	c := New(&group.Group{Coordinator: ts.URL, Token: "tok", DevIdentityEmail: "a@example.org"})
	resp, err := c.Lod(t.Context(), http.MethodGet, "/v1/lod/stand", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("Status %d, erwartet 302 (roh)", resp.StatusCode)
	}
}
