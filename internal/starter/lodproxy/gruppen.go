package lodproxy

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/client"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
)

// Fehler der Gruppenzuordnung (der Weiterleiter macht daraus 404 bzw. 503).
var (
	// ErrUnbekannt: Zu dieser Serveradresse gibt es keine eingerichtete Gruppe.
	ErrUnbekannt = errors.New("keine Wanderwelt-Gruppe mit dieser Serveradresse")
	// ErrNichtErreichbar: Die Gruppe ist (noch) nicht erreichbar, ihre
	// Adresse oder Welt ist unbekannt.
	ErrNichtErreichbar = errors.New("der Koordinator der Gruppe ist nicht erreichbar")
)

// Ziel ist die aufgelöste Gruppe zu einer Serveradresse.
type Ziel struct {
	// Client spricht mit dem Koordinator der Gruppe (mit der Anmeldung des
	// Starters).
	Client *client.Client
	// Welt: Kennung der aktiven Welt der Gruppe für ?welt= ("": nicht
	// angeben, der Koordinator kennt keine Welten).
	Welt string
}

// Aufloeser ordnet die Minecraft-Adresse, mit der der Spieler verbunden ist,
// einer Gruppe zu.
type Aufloeser interface {
	// Aufloesen liefert das Ziel zur Serveradresse oder ErrUnbekannt /
	// ErrNichtErreichbar.
	Aufloesen(ctx context.Context, adresse string) (Ziel, error)
	// Gruppen nennt die Gruppen, deren Adresse bekannt ist (für die Datei).
	Gruppen() []DateiGruppe
}

const (
	// weltFrisch: So alt darf die Weltwahl einer Gruppe höchstens sein, wenn
	// eine Anfrage sie braucht (wer hostet, kann sich ändern).
	weltFrisch = 30 * time.Second
	// unbekanntAbstand: Mindestabstand zwischen zwei Abfragen derselben
	// Gruppe, wenn eine Adresse nicht passt (kein Hammern auf den
	// Koordinator durch falsche Adressen).
	unbekanntAbstand = 10 * time.Second
	// veraltetMax: So lange gilt ein früherer Stand weiter, wenn der
	// Koordinator gerade nicht antwortet.
	veraltetMax = 30 * time.Minute
	// statusZeit begrenzt eine Statusabfrage.
	statusZeit = 10 * time.Second
)

// Gruppenquelle ist der Aufloeser über die eingerichteten Gruppen dieses PCs:
// Adresse (minecraft_address) und Welten stammen aus GET /v1/status des
// Koordinators jeder Gruppe (zwischengespeichert), die gewählte Welt aus der
// Datei welt.json der Gruppe.
type Gruppenquelle struct {
	// Liste liefert die eingerichteten Gruppen (Standard: group.List).
	Liste func() []group.Entry
	// Gewaehlt liefert die vom Spieler gewählte Welt einer Gruppe (Standard:
	// group.SelectedWorldOf).
	Gewaehlt func(id string) string
	// Name liefert den Anzeigenamen einer Gruppe (Standard: ihre Kennung).
	Name func(id string) string
	// NeuerClient baut den Client einer Gruppe (Standard: client.New).
	NeuerClient func(*group.Group) *client.Client
	// Geaendert wird (ohne gehaltene Sperre) gerufen, wenn sich die Menge der
	// bekannten Gruppenadressen geändert hat.
	Geaendert func()
	// Jetzt ist die Uhr (Standard: time.Now).
	Jetzt func() time.Time

	mu      sync.Mutex
	gruppen map[string]*gruppe
}

type gruppe struct {
	id string
	g  group.Group // Kopie: erkennt eine ausgetauschte Gruppendatei
	c  *client.Client

	refresh sync.Mutex // eine Abfrage zur Zeit

	// geschützt durch Gruppenquelle.mu:
	adresse    string // normalisiert ("" = unbekannt)
	rohAdresse string
	// lanAdresse/rohLan: zweite Adresse derselben Gruppe, die der Koordinator
	// nur Anfragenden im Netz des Hosts nennt (Status.LanAddress); leer, wenn
	// der letzte Status keine nannte.
	lanAdresse string
	rohLan     string
	status     *api.Status
	geholt     time.Time // letzter erfolgreicher Abruf
	versucht   time.Time // letzter Versuch
}

func (q *Gruppenquelle) jetzt() time.Time {
	if q.Jetzt != nil {
		return q.Jetzt()
	}
	return time.Now()
}

// abgleichenLocked gleicht die Gruppenliste mit den eingerichteten ab (neue
// Gruppe, geänderte Gruppendatei, entfernte Gruppe) und liefert die
// aktuellen Gruppen. Aufruf mit gehaltenem q.mu.
func (q *Gruppenquelle) abgleichenLocked() []*gruppe {
	liste := q.Liste
	if liste == nil {
		liste = group.List
	}
	neu := q.NeuerClient
	if neu == nil {
		neu = client.New
	}
	if q.gruppen == nil {
		q.gruppen = map[string]*gruppe{}
	}
	seen := map[string]bool{}
	var out []*gruppe
	for _, e := range liste() {
		if e.Group == nil {
			continue
		}
		seen[e.ID] = true
		g, ok := q.gruppen[e.ID]
		if !ok || g.g != *e.Group {
			old := g
			g = &gruppe{id: e.ID, g: *e.Group, c: neu(e.Group)}
			if old != nil { // Gruppendatei ausgetauscht (anderer Token): Adresse und Welten behalten
				g.adresse, g.rohAdresse, g.status, g.geholt = old.adresse, old.rohAdresse, old.status, old.geholt
				g.lanAdresse, g.rohLan = old.lanAdresse, old.rohLan
			}
			q.gruppen[e.ID] = g
		}
		out = append(out, g)
	}
	for id := range q.gruppen {
		if !seen[id] {
			delete(q.gruppen, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

// holen fragt den Status der Gruppe ab (eine Abfrage zur Zeit; wer wartet,
// sieht danach den frischen Stand). minAlter: ein Stand, der jünger ist, wird
// nicht erneut geholt. Liefert false, wenn die Gruppe jetzt keinen Stand hat.
func (q *Gruppenquelle) holen(ctx context.Context, g *gruppe, minAlter time.Duration) bool {
	g.refresh.Lock()
	defer g.refresh.Unlock()
	q.mu.Lock()
	jetzt := q.jetzt()
	if g.status != nil && jetzt.Sub(g.geholt) < minAlter {
		q.mu.Unlock()
		return true
	}
	// Gerade erst versucht (auch ohne Erfolg): nicht schon wieder fragen.
	if !g.versucht.IsZero() && jetzt.Sub(g.versucht) < unbekanntAbstand {
		ok := g.status != nil && jetzt.Sub(g.geholt) < veraltetMax
		q.mu.Unlock()
		return ok
	}
	g.versucht = jetzt
	c := g.c
	q.mu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, statusZeit)
	defer cancel()
	st, err := c.Status(cctx)

	q.mu.Lock()
	if err != nil || st == nil {
		ok := g.status != nil && q.jetzt().Sub(g.geholt) < veraltetMax
		q.mu.Unlock()
		return ok
	}
	alt, altLan := g.adresse, g.lanAdresse
	g.status = st
	g.geholt = q.jetzt()
	if key, ok := normAdresse(st.MinecraftAddress); ok {
		g.adresse, g.rohAdresse = key, st.MinecraftAddress
	}
	// Die LAN-Adresse folgt dem Status: fehlt sie (oder ist sie unlesbar),
	// gilt sie nicht mehr (anderes Netz als der Host).
	g.lanAdresse, g.rohLan = "", ""
	if key, ok := normAdresse(st.LanAddress); ok {
		g.lanAdresse, g.rohLan = key, st.LanAddress
	}
	geaendert := g.adresse != alt || g.lanAdresse != altLan
	q.mu.Unlock()
	if geaendert && q.Geaendert != nil {
		q.Geaendert()
	}
	return true
}

// AlleAktualisieren fragt jede eingerichtete Gruppe ab (Start und
// regelmäßig): So kennt die Datei die Adressen, bevor die Mod fragt.
func (q *Gruppenquelle) AlleAktualisieren(ctx context.Context) {
	q.mu.Lock()
	gs := q.abgleichenLocked()
	q.mu.Unlock()
	var wg sync.WaitGroup
	for _, g := range gs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q.holen(ctx, g, 0)
		}()
	}
	wg.Wait()
	// Eine entfernte Gruppe fällt aus der Datei: auch das ist eine Änderung.
	if q.Geaendert != nil {
		q.Geaendert()
	}
}

// Aufloesen siehe Aufloeser.
func (q *Gruppenquelle) Aufloesen(ctx context.Context, adresse string) (Ziel, error) {
	key, ok := normAdresse(adresse)
	if !ok {
		return Ziel{}, ErrUnbekannt
	}
	finden := func() (*gruppe, bool) {
		q.mu.Lock()
		defer q.mu.Unlock()
		gs := q.abgleichenLocked()
		for _, g := range gs {
			if g.adresse == key || (g.lanAdresse != "" && g.lanAdresse == key) {
				return g, true
			}
		}
		return nil, false
	}
	g, ok := finden()
	if !ok {
		// Unbekannt: die Gruppen ohne bekannte Adresse (und veraltete) einmal
		// abfragen; Mindestabstand schützt vor Dauerabfragen.
		q.mu.Lock()
		gs := q.abgleichenLocked()
		q.mu.Unlock()
		offen := false
		for _, c := range gs {
			if !q.holen(ctx, c, unbekanntAbstand) {
				offen = true
			}
		}
		if g, ok = finden(); !ok {
			if offen {
				return Ziel{}, ErrNichtErreichbar
			}
			return Ziel{}, ErrUnbekannt
		}
	}
	// Die Welt: frisch genug (30 s), sonst neu abfragen; der alte Stand gilt
	// weiter, wenn der Koordinator gerade nicht antwortet.
	if !q.holen(ctx, g, weltFrisch) {
		return Ziel{}, ErrNichtErreichbar
	}
	q.mu.Lock()
	st := g.status
	id := g.id
	c := g.c
	q.mu.Unlock()
	gewaehlt := ""
	if q.Gewaehlt != nil {
		gewaehlt = q.Gewaehlt(id)
	} else {
		gewaehlt = group.SelectedWorldOf(id)
	}
	return Ziel{Client: c, Welt: aktiveWelt(st, gewaehlt)}, nil
}

// aktiveWelt: die laufende Welt, sonst die gewählte, sonst die erste; "" ohne
// Weltliste (Koordinator ohne Welten). Dieselbe Regel wie beim Spielen.
func aktiveWelt(st *api.Status, gewaehlt string) string {
	if st == nil || len(st.Worlds) == 0 {
		return ""
	}
	has := func(id string) bool {
		for _, w := range st.Worlds {
			if w.ID == id {
				return true
			}
		}
		return false
	}
	switch {
	case st.RunningWorld != "" && has(st.RunningWorld):
		return st.RunningWorld
	case gewaehlt != "" && has(gewaehlt):
		return gewaehlt
	}
	return st.Worlds[0].ID
}

// Gruppen siehe Aufloeser.
func (q *Gruppenquelle) Gruppen() []DateiGruppe {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []DateiGruppe
	for _, g := range q.abgleichenLocked() {
		if g.adresse == "" {
			continue
		}
		name := g.id
		if q.Name != nil {
			if n := q.Name(g.id); n != "" {
				name = n
			}
		}
		out = append(out, DateiGruppe{Adresse: g.rohAdresse, Name: name})
		// Die LAN-Adresse ist eine zweite Adresse derselben Gruppe: die Mod
		// meldet sich auch dort (Umleitung per /transfer ins LAN).
		if g.lanAdresse != "" && g.lanAdresse != g.adresse {
			out = append(out, DateiGruppe{Adresse: g.rohLan, Name: name})
		}
	}
	return out
}
