package server_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/koord/server"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/client"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

func TestSameNetwork(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.2.3.4", "1.2.3.4", true},
		{"1.2.3.4", "1.2.3.5", false},
		{"2001:db8:1:2::a", "2001:db8:1:2::b", true},
		{"2001:db8:1:2::a", "2001:db8:1:3::a", false},
		{"1.2.3.4", "2001:db8::1", false},
		{"", "1.2.3.4", false},
		{"", "", false},
	} {
		if got := server.SameNetwork(net.ParseIP(c.a), net.ParseIP(c.b)); got != c.want {
			t.Errorf("sameNetwork(%q, %q) = %v, erwartet %v", c.a, c.b, got, c.want)
		}
	}
}

func TestClientIP(t *testing.T) {
	for _, c := range []struct {
		remote, xff, want string
	}{
		{"127.0.0.1:5000", "9.9.9.9", "9.9.9.9"},
		{"127.0.0.1:5000", "1.1.1.1, 9.9.9.9", "9.9.9.9"},
		{"8.8.8.8:5000", "9.9.9.9", "8.8.8.8"},
		// Loopback oder unspezifiziert ist nie eine brauchbare öffentliche
		// Adresse (fail-closed): nil, damit sameNetwork false ergibt.
		{"127.0.0.1:5000", "", ""},
		{"127.0.0.1:5000", "kaputt", ""},
		{"127.0.0.1:5000", "127.0.0.1", ""},
		{"127.0.0.1:5000", "::1", ""},
		{"127.0.0.1:5000", "0.0.0.0", ""},
		{"[::1]:5000", "", ""},
		{"0.0.0.0:5000", "", ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		got := server.ClientIP(r)
		if c.want == "" {
			if got != nil {
				t.Errorf("clientIP(%s, XFF %q) = %v, erwartet nil", c.remote, c.xff, got)
			}
		} else if got == nil || got.String() != c.want {
			t.Errorf("clientIP(%s, XFF %q) = %v, erwartet %s", c.remote, c.xff, got, c.want)
		}
	}
}

// Mehrere X-Forwarded-For-Zeilen kann tunneld nicht erzeugen; der Client
// könnte sie schicken. Dann wird keine gewertet (Loopback ⇒ nil).
func TestClientIPMehrereXFFZeilen(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Add("X-Forwarded-For", "1.1.1.1")
	r.Header.Add("X-Forwarded-For", "9.9.9.9")
	if got := server.ClientIP(r); got != nil {
		t.Errorf("clientIP mit zwei XFF-Zeilen = %v, erwartet nil", got)
	}
}

// lanEnv: ein Server mit gestellter Uhr; Anfragen tragen X-Forwarded-For wie
// von tunneld.
type lanEnv struct {
	t     *testing.T
	base  string
	srv   http.Handler
	clk   *fakeClock
	lease int64 // Zuschlag des ersten Hosts (Alice)
}

func newLanEnv(t *testing.T) *lanEnv {
	t.Helper()
	srv, clk, _ := newServer(t, "dev")
	srv.SetNow(clk.Now)
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	e := &lanEnv{t: t, base: ts.URL, srv: srv, clk: clk}
	e.lease = e.newHost(userA, "pc-a")
	return e
}

func (e *lanEnv) newHost(as who, machine string) int64 {
	e.t.Helper()
	r := playElection(e.t, e.base, e.clk, as, api.PlayRequest{MachineID: machine})
	if r.status != http.StatusOK || r.resp.Role != api.RoleHost {
		e.t.Fatalf("kein Zuschlag: %d %+v", r.status, r.resp)
	}
	return r.resp.LeaseID
}

// do schickt eine Anfrage, als käme sie von ip, und liest eine 2xx-Antwort
// nach out.
func (e *lanEnv) do(as who, ip, method, path string, in, out any) int {
	e.t.Helper()
	var body []byte
	if in != nil {
		body, _ = json.Marshal(in)
	}
	req, err := http.NewRequest(method, e.base+path, bytes.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	setIdentity(req, as)
	req.Header.Set("X-Forwarded-For", ip)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 300 && out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			e.t.Fatalf("%s %s: Antwort nicht lesbar: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

func (e *lanEnv) beat(as who, ip string, req api.HeartbeatRequest) (api.HeartbeatResponse, int) {
	e.t.Helper()
	var resp api.HeartbeatResponse
	code := e.do(as, ip, http.MethodPost, "/v1/lease/heartbeat", req, &resp)
	return resp, code
}

func (e *lanEnv) status(as who, ip string) api.Status {
	e.t.Helper()
	var st api.Status
	if code := e.do(as, ip, http.MethodGet, "/v1/status", nil, &st); code != http.StatusOK {
		e.t.Fatalf("Status: %d", code)
	}
	return st
}

func TestLanStatusNurImSelbenNetz(t *testing.T) {
	e := newLanEnv(t)
	const lan = "192.168.178.40:25565"
	resp, code := e.beat(userA, "87.1.1.1", api.HeartbeatRequest{LeaseID: e.lease, MachineID: "pc-a", Ready: true, LanAddress: lan})
	if code != http.StatusOK {
		t.Fatalf("Lebenszeichen: %d", code)
	}
	if !resp.LanOK {
		t.Error("LanOK fehlt in der Antwort")
	}
	if st := e.status(userB, "87.1.1.1"); st.LanAddress != lan {
		t.Errorf("Status vom selben Netz: lan_address %q, erwartet %q", st.LanAddress, lan)
	}
	if st := e.status(userB, "87.1.1.2"); st.LanAddress != "" {
		t.Errorf("Status von fremdem Netz: lan_address %q, erwartet leer", st.LanAddress)
	}
	// Eine leere Adresse im nächsten Lebenszeichen löscht sie.
	e.beat(userA, "87.1.1.1", api.HeartbeatRequest{LeaseID: e.lease, MachineID: "pc-a", Ready: true})
	if st := e.status(userB, "87.1.1.1"); st.LanAddress != "" {
		t.Errorf("nach leerer Adresse: lan_address %q, erwartet leer", st.LanAddress)
	}
	// Eine ungültige Adresse zählt als leer.
	for _, bad := range []string{"keine-adresse", "192.168.178.40", ":25565", "192.168.178.40:abc"} {
		e.beat(userA, "87.1.1.1", api.HeartbeatRequest{LeaseID: e.lease, MachineID: "pc-a", Ready: true, LanAddress: bad})
		if st := e.status(userB, "87.1.1.1"); st.LanAddress != "" {
			t.Errorf("ungültige Adresse %q: lan_address %q, erwartet leer", bad, st.LanAddress)
		}
	}
}

func TestLanHeartbeatAntwort(t *testing.T) {
	e := newLanEnv(t)
	hb := api.HeartbeatRequest{LeaseID: e.lease, MachineID: "pc-a", Ready: true, LanAddress: "192.168.178.40:25565"}
	resp, _ := e.beat(userA, "87.1.1.1", hb)
	if !resp.LanOK || len(resp.LanPlayers) != 0 {
		t.Fatalf("erstes Lebenszeichen: %+v", resp)
	}
	// Bob (Minecraft-Name „Bob“) meldet sich aus dem Netz des Hosts.
	if code := e.do(userB, "87.1.1.1", http.MethodPost, "/v1/lan/reachable", nil, nil); code != http.StatusNoContent {
		t.Fatalf("Meldung im selben Netz: %d, erwartet 204", code)
	}
	resp, _ = e.beat(userA, "87.1.1.1", hb)
	if !slices.Equal(resp.LanPlayers, []string{"Bob"}) {
		t.Fatalf("LanPlayers: %v, erwartet [Bob]", resp.LanPlayers)
	}
	// Der Host lebt weiter (jede Minute ein Lebenszeichen): nach 9 Minuten
	// gilt die Meldung noch, nach 11 ist sie veraltet.
	for min := 1; min <= 11; min++ {
		e.clk.Advance(time.Minute)
		resp, code := e.beat(userA, "87.1.1.1", hb)
		if code != http.StatusOK {
			t.Fatalf("Lebenszeichen nach %d min: %d", min, code)
		}
		if min == 9 && !slices.Equal(resp.LanPlayers, []string{"Bob"}) {
			t.Fatalf("LanPlayers nach 9 min: %v, erwartet [Bob]", resp.LanPlayers)
		}
		if min == 11 && len(resp.LanPlayers) != 0 {
			t.Fatalf("LanPlayers nach 11 min: %v, erwartet leer", resp.LanPlayers)
		}
	}
	// Aus einem fremden Netz: 409.
	if code := e.do(userB, "87.1.1.2", http.MethodPost, "/v1/lan/reachable", nil, nil); code != http.StatusConflict {
		t.Errorf("Meldung aus fremdem Netz: %d, erwartet 409", code)
	}
}

func TestLanReachableFehlerfaelle(t *testing.T) {
	e := newLanEnv(t)
	// Noch keine LAN-Adresse gemeldet: 409.
	if code := e.do(userB, "87.1.1.1", http.MethodPost, "/v1/lan/reachable", nil, nil); code != http.StatusConflict {
		t.Errorf("ohne LAN-Adresse: %d, erwartet 409", code)
	}
	e.beat(userA, "87.1.1.1", api.HeartbeatRequest{LeaseID: e.lease, MachineID: "pc-a", Ready: true, LanAddress: "192.168.178.40:25565"})
	// Nicht-Mitglied: 403.
	if code := e.do(stranger, "87.1.1.1", http.MethodPost, "/v1/lan/reachable", nil, nil); code != http.StatusForbidden {
		t.Errorf("Gast: %d, erwartet 403", code)
	}
}

// Ein Mitglied ohne Minecraft-Namen (Carol) kann sich nicht melden: 400.
func TestLanOhneMinecraftName(t *testing.T) {
	m := newMemberEnv(t, t.TempDir(), gib)
	l := m.host()
	e := &lanEnv{t: t, base: m.base, clk: m.clk, lease: l}
	e.beat(userA, "87.1.1.1", api.HeartbeatRequest{LeaseID: l, MachineID: "pc-a", Ready: true, LanAddress: "192.168.178.40:25565"})
	if code := e.do(userC, "87.1.1.1", http.MethodPost, "/v1/lan/reachable", nil, nil); code != http.StatusBadRequest {
		t.Errorf("Mitglied ohne Namen: %d, erwartet 400", code)
	}
}

func TestLanNeuerZuschlagVergisst(t *testing.T) {
	e := newLanEnv(t)
	hb := api.HeartbeatRequest{LeaseID: e.lease, MachineID: "pc-a", Ready: true, LanAddress: "192.168.178.40:25565"}
	e.beat(userA, "87.1.1.1", hb)
	if code := e.do(userB, "87.1.1.1", http.MethodPost, "/v1/lan/reachable", nil, nil); code != http.StatusNoContent {
		t.Fatalf("Meldung: %d", code)
	}
	// Alice gibt zurück; Bob wird neuer Host (im selben Netz).
	if code := e.do(userA, "87.1.1.1", http.MethodPost, "/v1/lease/release", api.ReleaseRequest{LeaseID: e.lease, MachineID: "pc-a"}, nil); code != http.StatusNoContent {
		t.Fatalf("Rückgabe: %d", code)
	}
	if st := e.status(userB, "87.1.1.1"); st.LanAddress != "" {
		t.Errorf("Status ohne Host: lan_address %q", st.LanAddress)
	}
	lease2 := e.newHost(userB, "pc-b")
	if st := e.status(userA, "87.1.1.1"); st.LanAddress != "" {
		t.Errorf("neuer Host ohne LAN-Adresse: lan_address %q, erwartet leer", st.LanAddress)
	}
	resp, code := e.beat(userB, "87.1.1.1", api.HeartbeatRequest{LeaseID: lease2, MachineID: "pc-b", Ready: true})
	if code != http.StatusOK {
		t.Fatalf("Lebenszeichen des neuen Hosts: %d", code)
	}
	if len(resp.LanPlayers) != 0 {
		t.Errorf("neuer Host sieht alte LanPlayers: %v", resp.LanPlayers)
	}
	if st := e.status(userA, "87.1.1.1"); st.LanAddress != "" {
		t.Errorf("neuer Host ohne LAN-Adresse: lan_address %q, erwartet leer", st.LanAddress)
	}
}

// Der Client-Aufruf trifft die Route: Ohne LAN-Adresse des Hosts ein
// *StatusError 409, mit ihr nil. Ein Vorsatz setzt X-Forwarded-For wie
// tunneld (beide aus demselben öffentlichen Netz); ohne ihn wäre die
// Gegenstelle Loopback und gälte nie als dasselbe Netz.
func TestLanClientReachable(t *testing.T) {
	e := newLanEnv(t)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Forwarded-For", "87.1.1.1")
		e.srv.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	cli := client.New(&group.Group{Coordinator: proxy.URL, DevIdentityEmail: emailB})
	err := cli.LanReachable(t.Context())
	if se, ok := errors.AsType[*client.StatusError](err); !ok || se.StatusCode != http.StatusConflict {
		t.Fatalf("ohne LAN-Adresse: %v, erwartet *StatusError 409", err)
	}
	e.beat(userA, "87.1.1.1", api.HeartbeatRequest{LeaseID: e.lease, MachineID: "pc-a", Ready: true, LanAddress: "192.168.178.40:25565"})
	if err := cli.LanReachable(t.Context()); err != nil {
		t.Fatalf("mit LAN-Adresse: %v", err)
	}
	resp, _ := e.beat(userA, "87.1.1.1", api.HeartbeatRequest{LeaseID: e.lease, MachineID: "pc-a", Ready: true, LanAddress: "192.168.178.40:25565"})
	if !slices.Equal(resp.LanPlayers, []string{"Bob"}) {
		t.Errorf("LanPlayers: %v, erwartet [Bob]", resp.LanPlayers)
	}
}

// Das Lebenszeichen des wartenden Übergabe-Zuschlags (isIncoming-Zweig) ist
// kein Host-Lebenszeichen: Es ändert den LAN-Stand des laufenden Hosts nicht
// (weder Adresse noch Meldungen) und liefert kein LanOK/LanPlayers.
func TestLanWartenderZuschlagAendertNichts(t *testing.T) {
	h := newHoEnv(t)
	lidA := h.hostWithPlayers(userA, pcA1)
	e := &lanEnv{t: t, base: h.base, clk: h.clk, lease: lidA}
	const lan = "192.168.178.40:25565"
	hb := api.HeartbeatRequest{LeaseID: lidA, MachineID: pcA1, Ready: true, Players: []string{"Alice", "Bob"}, LanAddress: lan}
	e.beat(userA, "87.1.1.1", hb)
	if code := e.do(userB, "87.1.1.1", http.MethodPost, "/v1/lan/reachable", nil, nil); code != http.StatusNoContent {
		t.Fatalf("Meldung: %d", code)
	}

	h.present(userB, pcB, true) // Bob meldet sich übernahmebereit
	st := h.mustStart(userA, pcA1, lidA)
	h.mustReady(userA, pcA1, lidA, st.HandoverID)
	o := h.present(userB, pcB, true).Handover
	if o == nil {
		t.Fatal("kein Angebot an den Kandidaten")
	}

	// Der wartende Zuschlag schickt ein Lebenszeichen mit anderer
	// LAN-Adresse und aus einem anderen Netz.
	resp, code := e.beat(userB, "87.9.9.9", api.HeartbeatRequest{LeaseID: o.LeaseID, MachineID: pcB, Ready: true, Players: []string{"Bob"}, LanAddress: "10.0.0.5:25565"})
	if code != http.StatusOK {
		t.Fatalf("Lebenszeichen des wartenden Zuschlags: %d", code)
	}
	if resp.LanOK || len(resp.LanPlayers) != 0 {
		t.Errorf("wartender Zuschlag bekam LanOK/LanPlayers: %+v", resp)
	}
	if got := e.status(userB, "87.1.1.1").LanAddress; got != lan {
		t.Errorf("LAN-Adresse des Hosts nach fremdem Lebenszeichen: %q, erwartet %q", got, lan)
	}
	if got := e.status(userB, "87.9.9.9").LanAddress; got != "" {
		t.Errorf("Status aus dem Netz des Wartenden: lan_address %q, erwartet leer", got)
	}
	// Die Meldung des Host-Netzes lebt weiter.
	resp, _ = e.beat(userA, "87.1.1.1", hb)
	if !slices.Equal(resp.LanPlayers, []string{"Bob"}) {
		t.Errorf("LanPlayers nach Lebenszeichen des Wartenden: %v, erwartet [Bob]", resp.LanPlayers)
	}
}
