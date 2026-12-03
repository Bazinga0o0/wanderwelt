package lodproxy

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

const (
	testDomain = "mc.example.org:15565"
	testLan    = "192.168.178.40:25565"
)

// lanQuelle baut eine Gruppenquelle mit einer Gruppe und zählt die
// Geaendert-Rufe.
func lanQuelle(t *testing.T, k *koord) (*Gruppenquelle, *atomic.Int32) {
	t.Helper()
	var geaendert atomic.Int32
	q := &Gruppenquelle{
		Liste:     func() []group.Entry { return []group.Entry{k.eintrag("eins")} },
		Gewaehlt:  func(string) string { return "" },
		Geaendert: func() { geaendert.Add(1) },
	}
	return q, &geaendert
}

func TestAufloesenLanAdresse(t *testing.T) {
	k := neuerKoord(t, testDomain, "w1")
	k.setze(func(k *koord) { k.lan = testLan })
	q, _ := lanQuelle(t, k)
	ctx := context.Background()

	zDomain, err := q.Aufloesen(ctx, testDomain)
	if err != nil {
		t.Fatal(err)
	}
	zLan, err := q.Aufloesen(ctx, testLan)
	if err != nil {
		t.Fatalf("LAN-Adresse nicht aufgelöst: %v", err)
	}
	if zLan.Client != zDomain.Client || zLan.Welt != zDomain.Welt {
		t.Errorf("LAN-Adresse liefert eine andere Gruppe: %+v gegen %+v", zLan, zDomain)
	}
}

func TestGruppenMitLanAdresse(t *testing.T) {
	k := neuerKoord(t, testDomain, "w1")
	k.setze(func(k *koord) { k.lan = testLan })
	q, _ := lanQuelle(t, k)
	q.Name = func(string) string { return "Meine Gruppe" }
	q.AlleAktualisieren(context.Background())

	gs := q.Gruppen()
	if len(gs) != 2 {
		t.Fatalf("Gruppen = %+v, erwartet zwei Einträge", gs)
	}
	if gs[0] != (DateiGruppe{Adresse: testDomain, Name: "Meine Gruppe"}) ||
		gs[1] != (DateiGruppe{Adresse: testLan, Name: "Meine Gruppe"}) {
		t.Errorf("Gruppen = %+v", gs)
	}
}

func TestLanAdresseVerschwindet(t *testing.T) {
	k := neuerKoord(t, testDomain, "w1")
	k.setze(func(k *koord) { k.lan = testLan })
	q, geaendert := lanQuelle(t, k)
	ctx := context.Background()
	q.AlleAktualisieren(ctx)
	if _, err := q.Aufloesen(ctx, testLan); err != nil {
		t.Fatal(err)
	}

	// Der nächste Status nennt keine LAN-Adresse mehr (Spieler nicht mehr im
	// Netz des Hosts): Uhr vor, damit der Zwischenspeicher abläuft.
	k.setze(func(k *koord) { k.lan = "" })
	jetzt := time.Now().Add(time.Minute)
	q.mu.Lock()
	q.Jetzt = func() time.Time { return jetzt }
	q.mu.Unlock()
	vorher := geaendert.Load()
	if _, err := q.Aufloesen(ctx, testDomain); err != nil { // holt den frischen Status
		t.Fatal(err)
	}
	if geaendert.Load() == vorher {
		t.Error("Geaendert wurde beim Verschwinden der LAN-Adresse nicht gerufen")
	}
	if _, err := q.Aufloesen(ctx, testLan); err != ErrUnbekannt {
		t.Errorf("LAN-Adresse nach dem Verschwinden: %v, erwartet ErrUnbekannt", err)
	}
	gs := q.Gruppen()
	if len(gs) != 1 || gs[0].Adresse != testDomain {
		t.Errorf("Gruppen = %+v, erwartet nur die Domain", gs)
	}
}
