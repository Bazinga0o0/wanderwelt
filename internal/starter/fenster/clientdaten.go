package fenster

import (
	"context"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Erkennung der Launcher und Profile für den Reiter Einstellungen › Client.
// Die Instanz liest die Launcher-Dateien (die Modrinth-Datenbank kann
// dauern); das Fenster fragt sie in einer eigenen Goroutine und nur bei
// sichtbarem Reiter, beim Öffnen des Reiters und auf „Neu erkennen“ – nie im
// Takt und nie in der Oberfläche.

// clientFrist: Obergrenze der Abfrage (die Instanz liest mehrere Launcher).
const clientFrist = 40 * time.Second

// clientDaten sind die Erkennung im Schnappschuss.
type clientDaten struct {
	e      *fensterapi.ClientErkennung
	err    string // Abfrage gescheitert (e bleibt der letzte gute Stand)
	ab     time.Time
	laeuft bool
	neu    bool // „Neu erkennen“ gewünscht (die Instanz liest dann frisch)
}

// clientQuelle ist die Fähigkeit der Quelle, die Erkennung zu holen
// (*fensterapi.Client kann es; andere Quellen, etwa in Tests, müssen es nicht).
type clientQuelle interface {
	ClientProfile(ctx context.Context, neu bool) (*fensterapi.ClientErkennung, error)
}

// clientRunde holt die Erkennung, wenn der Reiter Client sichtbar ist und
// noch keine (oder seit dem Öffnen des Reiters keine neue) geholt wurde oder
// „Neu erkennen“ gewünscht ist.
func (d *daten) clientRunde(ctx context.Context, c quelle, r reiter) {
	cq, ok := c.(clientQuelle)
	d.mu.Lock()
	cd := &d.s.client
	hole := ok && r == reiterClient && !cd.laeuft && (cd.neu || cd.ab.IsZero())
	neu := cd.neu
	if hole {
		cd.laeuft, cd.neu = true, false
	}
	d.mu.Unlock()
	if hole {
		go d.clientHolen(ctx, cq, neu)
	}
}

func (d *daten) clientHolen(ctx context.Context, cq clientQuelle, neu bool) {
	actx, cancel := context.WithTimeout(ctx, clientFrist)
	e, err := cq.ClientProfile(actx, neu)
	cancel()
	if ctx.Err() != nil {
		return
	}
	d.mu.Lock()
	cd := &d.s.client
	cd.laeuft, cd.ab = false, d.jetzt()
	if err != nil {
		cd.err = err.Error()
	} else {
		cd.e, cd.err = e, ""
	}
	d.mu.Unlock()
	d.malen(true)
}

// clientNeuLaden verlangt eine frische Erkennung („Neu erkennen“, nach einer
// Wahl oder Installation).
func (d *daten) clientNeuLaden() {
	d.mu.Lock()
	d.s.client.neu = true
	d.mu.Unlock()
	d.wecken()
}

// aktionAntwort schickt eine Aktion wie daten.aktion und liest zusätzlich die
// JSON-Antwort der Instanz nach T; fertig läuft danach in der Oberfläche. Kann
// die Quelle keine Antworten lesen (Test-Quellen), bleibt T leer.
func aktionAntwort[T any](d *daten, name string, body any, fertig func(T, error)) {
	d.mu.Lock()
	c := d.c
	d.mu.Unlock()
	if c == nil {
		d.auftrag(func() { var z T; fertig(z, fensterapi.ErrLaeuftNicht) })
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), aktionsFrist)
		var out T
		var err error
		if aq, ok := c.(antwortQuelle); ok {
			err = aq.AktionAntwort(ctx, name, body, &out)
		} else {
			err = c.Aktion(ctx, name, body)
		}
		cancel()
		d.auftrag(func() { fertig(out, err) })
		d.wecken()
	}()
}
