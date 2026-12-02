package fenster

import (
	"context"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"
)

// Datenschicht der Mod-Bibliothek (Einstellungen › Client): Die Instanz wertet
// den Mods-Ordner des gewählten Profils aus. Das kann bei großen Ordnern
// dauern und gehört deshalb NICHT in den Takt des Zustands: Das Fenster fragt
// GET /v1/clientmods in einer eigenen Goroutine und nur bei sichtbarem Reiter
//
//   - beim Öffnen des Reiters,
//   - nach einem Wechsel von Launcher oder Profil,
//   - auf „Neu einlesen“ (dann mit neu=1),
//   - einmal, wenn eine Änderung (Anwenden) zu Ende gegangen ist.
//
// Plan und Anwenden sind eigene Aufträge des Nutzers; den Fortschritt liest
// die Oberfläche aus Zustand.ClientMods.Aktion (im Takt des Zustands, ohne
// dass die Instanz dafür Dateien liest).

// modsQuelle ist die Fähigkeit der Quelle, die Mod-Bibliothek zu bedienen
// (*fensterapi.Client kann es; ältere Quellen und Tests müssen es nicht).
type modsQuelle interface {
	ClientMods(ctx context.Context, neu bool) (*fensterapi.ClientMods, error)
	ClientModsPlan(ctx context.Context, ausw fensterapi.ClientModsAuswahl) (*fensterapi.ClientModsPlan, error)
	ClientModsAnwenden(ctx context.Context, planID string) (*fensterapi.ClientModAktion, error)
}

// modsFrist: Obergrenze der Auswertung und des Plans (die Instanz liest den
// Ordner und fragt gegebenenfalls Katalog und Grafikkarte ab).
const modsFrist = 40 * time.Second

// modsDaten sind die Auswertung im Schnappschuss.
type modsDaten struct {
	m      *fensterapi.ClientMods
	err    string // Abfrage gescheitert (m bleibt der letzte gute Stand)
	ab     time.Time
	laeuft bool
	neu    bool // „Neu einlesen“ gewünscht
	// schluessel: das Profil, für das zuletzt geholt wurde (Wechsel → neu holen).
	schluessel string
	// nr zählt die erfolgreichen Auswertungen; die Ansicht setzt ihre Haken
	// bei jeder neuen zurück auf den gespeicherten Wunsch.
	nr uint64
	// fertig: Beginn der zuletzt gesehenen beendeten Änderung (eine neue
	// beendete Änderung → einmal neu auswerten).
	fertig time.Time
}

// modsSchluessel kennzeichnet das Profil, zu dem eine Auswertung gehört.
func modsSchluessel(z *fensterapi.Zustand) string {
	if z == nil {
		return ""
	}
	v := "0"
	if z.ClientMods.Verfuegbar {
		v = "1"
	}
	w := z.ClientWahl
	return w.Launcher + "\x00" + w.ProfilID + "\x00" + w.ModsOrdner + "\x00" + v
}

// modsRunde wertet den Mods-Ordner aus, wenn der Reiter Client sichtbar ist
// und einer der Anlässe oben vorliegt – sonst nie (kein Takt).
func (d *daten) modsRunde(ctx context.Context, c quelle, r reiter) {
	mq, ok := c.(modsQuelle)
	d.mu.Lock()
	md := &d.s.mods
	z := d.s.z
	var key string
	var fertig time.Time
	if z != nil {
		key = modsSchluessel(z)
		if a := z.ClientMods.Aktion; a.Fertig && !a.Laeuft {
			fertig = a.Gestartet
		}
	}
	hole := ok && r == reiterClient && z != nil && !md.laeuft &&
		(md.neu || md.ab.IsZero() || key != md.schluessel || (!fertig.IsZero() && !fertig.Equal(md.fertig)))
	neu := md.neu
	if hole {
		md.laeuft, md.neu = true, false
		md.schluessel, md.fertig = key, fertig
	}
	d.mu.Unlock()
	if hole {
		go d.modsHolen(ctx, mq, neu)
	}
}

func (d *daten) modsHolen(ctx context.Context, mq modsQuelle, neu bool) {
	actx, cancel := context.WithTimeout(ctx, modsFrist)
	m, err := mq.ClientMods(actx, neu)
	cancel()
	if ctx.Err() != nil {
		return
	}
	d.mu.Lock()
	md := &d.s.mods
	md.laeuft, md.ab = false, d.jetzt()
	if err != nil {
		md.err = err.Error()
	} else {
		md.m, md.err = m, ""
		md.nr++
	}
	d.mu.Unlock()
	d.malen(true)
}

// modsNeuLaden verlangt eine frische Auswertung („Neu einlesen“).
func (d *daten) modsNeuLaden() {
	d.mu.Lock()
	d.s.mods.neu = true
	d.mu.Unlock()
	d.wecken()
}

// modsAuftrag schickt eine Anfrage an die Mod-Bibliothek der Instanz in einer
// eigenen Goroutine; fertig läuft danach in der Oberfläche. Kann die Quelle
// die Mod-Bibliothek nicht (ältere Instanz), ist das der Fehler.
func modsAuftrag[T any](d *daten, frist time.Duration, f func(context.Context, modsQuelle) (T, error), fertig func(T, error)) {
	d.mu.Lock()
	c := d.c
	d.mu.Unlock()
	var zero T
	if c == nil {
		d.auftrag(func() { fertig(zero, fensterapi.ErrLaeuftNicht) })
		return
	}
	mq, ok := c.(modsQuelle)
	if !ok {
		d.auftrag(func() { fertig(zero, errModsUnbekannt) })
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), frist)
		out, err := f(ctx, mq)
		cancel()
		d.auftrag(func() { fertig(out, err) })
		d.wecken()
	}()
}

type modsFehler string

func (e modsFehler) Error() string { return string(e) }

const errModsUnbekannt = modsFehler("die laufende wanderwelt-Version kennt die Mod-Bibliothek noch nicht – bitte wanderwelt neu starten")

// modsPlanen fragt den Plan zur Auswahl ab (keine Nebenwirkung).
func (d *daten) modsPlanen(ausw fensterapi.ClientModsAuswahl, fertig func(*fensterapi.ClientModsPlan, error)) {
	modsAuftrag(d, modsFrist, func(ctx context.Context, q modsQuelle) (*fensterapi.ClientModsPlan, error) {
		return q.ClientModsPlan(ctx, ausw)
	}, fertig)
}

// modsAnwenden führt den Plan planID aus (die Instanz tut es im Hintergrund).
func (d *daten) modsAnwenden(planID string, fertig func(*fensterapi.ClientModAktion, error)) {
	modsAuftrag(d, aktionsFrist, func(ctx context.Context, q modsQuelle) (*fensterapi.ClientModAktion, error) {
		return q.ClientModsAnwenden(ctx, planID)
	}, fertig)
}
