package app

import (
	"context"
	"log"
	"net"
	"sync"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/client"
)

const (
	// lanDialZeit begrenzt den Verbindungsversuch zur LAN-Adresse des Hosts.
	lanDialZeit = 1500 * time.Millisecond
	// lanAbfrage: So oft fragt ein Mitspieler den Gruppenstatus nach einer
	// (neuen) LAN-Adresse des Hosts.
	lanAbfrage = 60 * time.Second
	// lanErneuern: So alt darf die letzte erfolgreiche Meldung höchstens sein;
	// der Koordinator vergisst eine Meldung nach 10 Minuten.
	lanErneuern = 5 * time.Minute
)

// lanDial baut die Prüfverbindung auf (im Test austauschbar).
var lanDial = net.DialTimeout

// lanSollPruefen entscheidet, ob die LAN-Adresse jetzt geprüft und gemeldet
// werden soll: Es gibt eine Adresse, und sie ist neu (anders als die zuletzt
// erfolgreich gemeldete) oder die letzte erfolgreiche Meldung ist älter als
// lanErneuern (oder es gab noch keine).
func lanSollPruefen(adresse, letzteAdresse string, letzteMeldung, jetzt time.Time) bool {
	switch {
	case adresse == "":
		return false
	case adresse != letzteAdresse, letzteMeldung.IsZero():
		return true
	}
	return jetzt.Sub(letzteMeldung) >= lanErneuern
}

// lanPruefenUndMelden prüft, ob die LAN-Adresse des Hosts von hier aus
// erreichbar ist, und meldet das dem Koordinator (der dann Mitspieler im
// selben Netz per /transfer ins LAN umleitet).
func lanPruefenUndMelden(ctx context.Context, c *client.Client, lan string) error {
	conn, err := lanDial("tcp", lan, lanDialZeit)
	if err != nil {
		return err
	}
	conn.Close()
	return c.LanReachable(ctx)
}

// lanWaechter merkt sich, welche LAN-Adresse dieser Mitspieler zuletzt
// erfolgreich gemeldet hat. Nur Log, keine Anzeige im Fenster.
type lanWaechter struct {
	mu        sync.Mutex // hält auch während der Prüfung: eine Prüfung zur Zeit
	letzte    string     // zuletzt erfolgreich gemeldete Adresse
	meldung   time.Time  // Zeitpunkt dieser Meldung
	fehlerAdr string     // Adresse, deren Fehlschlag schon im Log steht
}

// pruefen wertet den Status aus: Ohne LAN-Adresse wird alles vergessen, sonst
// wird bei Bedarf (lanSollPruefen) geprüft und gemeldet. Ein Fehlschlag wird
// nur geloggt, wenn die Adresse eine andere ist als beim letzten Fehlschlag.
func (w *lanWaechter) pruefen(ctx context.Context, c *client.Client, st *api.Status, jetzt time.Time) {
	if st == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	lan := st.LanAddress
	if lan == "" {
		w.letzte, w.meldung, w.fehlerAdr = "", time.Time{}, ""
		return
	}
	if !lanSollPruefen(lan, w.letzte, w.meldung, jetzt) {
		return
	}
	if err := lanPruefenUndMelden(ctx, c, lan); err != nil {
		if ctx.Err() == nil && w.fehlerAdr != lan {
			log.Printf("LAN: %s nicht erreichbar oder nicht gemeldet: %v", lan, err)
		}
		w.fehlerAdr = lan
		return
	}
	if w.letzte != lan {
		log.Printf("LAN: %s erreichbar, gemeldet", lan)
	}
	w.letzte, w.meldung, w.fehlerAdr = lan, jetzt, ""
}

// lanSchleife fragt, solange dieser PC Mitspieler ist (Phase phJoined),
// alle lanAbfrage den Gruppenstatus ab und prüft die LAN-Adresse des Hosts
// bei Bedarf. Sie hängt am Mitspielen, nicht an watchJoin: Eine Übergabe
// beendet watchJoin, der Mitspieler bleibt aber dabei.
func (a *App) lanSchleife(ctx context.Context, c *client.Client, w *lanWaechter) {
	t := time.NewTicker(lanAbfrage)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		a.mu.Lock()
		joined := a.phase == phJoined
		a.mu.Unlock()
		if !joined {
			return
		}
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		st, err := c.Status(cctx)
		cancel()
		if err != nil {
			continue
		}
		w.pruefen(ctx, c, st, time.Now())
	}
}

// lanStarten startet die LAN-Schleife für ein neues Mitspielen (eine
// frühere endet) und liefert den Wächter für den Bereit-Rückruf.
func (a *App) lanStarten(c *client.Client) *lanWaechter {
	w := &lanWaechter{}
	ctx, cancel := context.WithCancel(a.ctx)
	a.mu.Lock()
	if a.lanCancel != nil {
		a.lanCancel()
	}
	a.lanCancel = cancel
	a.mu.Unlock()
	go a.lanSchleife(ctx, c, w)
	return w
}
