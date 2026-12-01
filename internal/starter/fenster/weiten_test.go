package fenster

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// antwortQuelle: wie aktionsQuelle, aber die Aktion „profil“ antwortet mit
// einem Hinweis (wie die neue Instanz bei einer Live-Änderung der Weiten).
type antwortQuelleTest struct {
	aktionsQuelle
	mu2     sync.Mutex
	hinweis string
}

func (q *antwortQuelleTest) AktionAntwort(ctx context.Context, name string, body, out any) error {
	if err := q.Aktion(ctx, name, body); err != nil {
		return err
	}
	q.mu2.Lock()
	h := q.hinweis
	q.mu2.Unlock()
	data, _ := json.Marshal(map[string]any{"xmx_mb": 4096, "hinweis": h})
	return json.Unmarshal(data, out)
}

// (g) Der Hinweis zu den Weiten steht nur beim Hosten.
func TestWeitenWarnungNurBeimHosten(t *testing.T) {
	if got := weitenWarnung(true); got != "Höhere Weiten belasten diesen PC sofort stärker." {
		t.Errorf("beim Hosten: %q", got)
	}
	if got := weitenWarnung(false); got != "" {
		t.Errorf("ohne Hosten: %q", got)
	}
}

// Die Zeile neben „Speichern“ sagt beim Hosten, dass Weiten sofort gelten;
// alles andere (und Weiten ohne Hosten) gilt erst beim nächsten Start.
func TestStartHinweis(t *testing.T) {
	basis := api.Profile{XmxMB: 4096, ViewDistance: 10, SimulationDistance: 8}
	weiten := basis
	weiten.ViewDistance = 14
	ram := basis
	ram.XmxMB = 8192
	beides := weiten
	beides.XmxMB = 8192
	tests := []struct {
		name    string
		form    api.Profile
		hostet  bool
		erwarte string
	}{
		{"nichts", basis, true, ""},
		{"Weiten beim Hosten", weiten, true, "Gilt sofort beim Speichern."},
		{"Weiten ohne Hosten", weiten, false, "Gilt ab dem nächsten Serverstart."},
		{"RAM beim Hosten", ram, true, "Gilt ab dem nächsten Serverstart."},
		{"beides beim Hosten", beides, true, "Weiten gelten sofort, der Rest ab dem nächsten Serverstart."},
	}
	for _, tt := range tests {
		if got := startHinweis(tt.form, basis, tt.hostet); got != tt.erwarte {
			t.Errorf("%s: %q, erwartet %q", tt.name, got, tt.erwarte)
		}
	}
}

// Speichern zeigt den Text der Instanz (Live-Änderung) statt der
// Standardbestätigung und behält ihn neben dem Knopf.
func TestSpeichernZeigtHinweisDerInstanz(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	z := beispielZustand(jetzt, true, true)
	z.Hosting = true
	b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z}, reiterHosten)
	q := &antwortQuelleTest{hinweis: "Gilt sofort: Sichtweite 14, Simulationsweite 10."}
	b.u.d.c = q
	b.bild()
	b.u.hosten.form.ViewDistance = 14
	b.u.hosten.speichern.Click()
	b.bild()
	ende := time.Now().Add(2 * time.Second)
	for len(b.u.hinweise) == 0 && time.Now().Before(ende) {
		time.Sleep(5 * time.Millisecond)
		b.bild()
	}
	if len(b.u.hinweise) != 1 || b.u.hinweise[0].text != q.hinweis {
		t.Fatalf("Hinweise %+v", b.u.hinweise)
	}
	if b.u.hosten.rueckmeldung != q.hinweis {
		t.Fatalf("Rückmeldung %q", b.u.hosten.rueckmeldung)
	}
	if got := q.liste(); len(got) != 1 || !strings.HasPrefix(got[0], "profil ") || !strings.Contains(got[0], `"view_distance":14`) {
		t.Fatalf("Aktionen %q", got)
	}
}

// Ohne Text der Instanz (nichts live geändert, oder ältere Instanz ohne
// AktionAntwort) bleibt es bei „Leistungsprofil gespeichert.“.
func TestSpeichernOhneHinweis(t *testing.T) {
	jetzt := time.Date(2026, 11, 23, 15, 30, 0, 0, time.Local)
	for name, q := range map[string]quelle{
		"leere Antwort":  &antwortQuelleTest{},
		"ältere Instanz": &aktionsQuelle{},
	} {
		z := beispielZustand(jetzt, true, false)
		b := neuerBedienTest(t, schnappschuss{verb: verbunden, runde: 1, z: z}, reiterHosten)
		b.u.d.c = q
		b.bild()
		b.u.hosten.form.XmxMB += 256
		b.u.hosten.speichern.Click()
		b.bild()
		ende := time.Now().Add(2 * time.Second)
		for len(b.u.hinweise) == 0 && time.Now().Before(ende) {
			time.Sleep(5 * time.Millisecond)
			b.bild()
		}
		if len(b.u.hinweise) != 1 || b.u.hinweise[0].text != "Leistungsprofil gespeichert." || b.u.hosten.rueckmeldung != "" {
			t.Errorf("%s: Hinweise %+v, Rückmeldung %q", name, b.u.hinweise, b.u.hosten.rueckmeldung)
		}
	}
}
