package modlib

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// Fortschritt wird während Anwenden gemeldet (vor jedem Schritt und beim
// Download alle paar KiB).
type Fortschritt struct {
	Schritt  int // 1-basiert
	Schritte int
	Aktion   Aktion
	Bytes    int64 // bisher geladen (nur Download)
	Gesamt   int64 // erwartete Größe, -1 unbekannt
}

// AktionErgebnis ist das Ergebnis eines Schritts.
type AktionErgebnis struct {
	Aktion Aktion
	Ok     bool
	// Gesperrt: Die Datei war gesperrt (Minecraft läuft). Ausschalten,
	// Einschalten und Entfernen sind gemerkt und werden beim nächsten Mal
	// angewendet; ein Update bleibt offen („Update verfügbar“).
	Gesperrt      bool
	Uebersprungen bool // nicht ausgeführt (Abhängigkeit fehlgeschlagen, Abbruch)
	Text          string
}

// Ergebnis ist das Ergebnis von Anwenden.
type Ergebnis struct {
	Aktionen []AktionErgebnis
	// Fehler: die Fehlertexte der gescheiterten Schritte.
	Fehler []string
}

// Anwenden führt den Plan aus, den Planen für dieselbe Auswahl erzeugt hat,
// wenn er noch derselbe ist (signatur): Es berechnet den Plan neu und lehnt
// bei Abweichung mit ErrPlanGeaendert ab – der Ordner kann sich seit der
// Rückfrage geändert haben. Nie läuft eine zweite Änderung zugleich
// (ErrBeschaeftigt). Ein gescheiterter Schritt bricht die übrigen nicht ab;
// Schritte, die auf einen gescheiterten angewiesen sind, werden übersprungen.
// fortschritt darf nil sein.
func (v *Verwalter) Anwenden(ctx context.Context, ordner, ziel string, katalog []api.ClientMod, bed Bedingungen, ausw Auswahl, signaturWert string, fortschritt func(Fortschritt)) (*Ergebnis, error) {
	if !v.anwende.TryLock() {
		return nil, ErrBeschaeftigt
	}
	defer v.anwende.Unlock()

	v.lesen.Lock()
	plan, z, err := v.planenMitZustand(ctx, ordner, ziel, katalog, bed, ausw)
	v.lesen.Unlock()
	if err != nil {
		return nil, err
	}
	if plan.Signatur != signaturWert {
		return nil, ErrPlanGeaendert
	}
	res := &Ergebnis{}
	if plan.Leer() {
		return res, nil
	}
	if fortschritt == nil {
		fortschritt = func(Fortschritt) {}
	}
	r := &lauf{v: v, ctx: ctx, ordner: z.Ordner, idx: katalogIndex(katalog), info: z.liste, fort: fortschritt, res: res,
		scheitert: map[string]bool{}, plan: plan}
	return res, r.durchfuehren()
}

type lauf struct {
	v         *Verwalter
	ctx       context.Context
	ordner    string
	idx       map[string]*api.ClientMod
	info      ListenInfo
	fort      func(Fortschritt)
	res       *Ergebnis
	scheitert map[string]bool
	plan      *Plan
}

func (r *lauf) durchfuehren() error {
	if r.plan.OrdnerAnlegen {
		if pf, err := os.Stat(filepath.Dir(r.ordner)); err != nil || !pf.IsDir() {
			return fmt.Errorf("%w: der übergeordnete Ordner von %s fehlt", ErrOrdner, r.ordner)
		}
		if err := os.Mkdir(r.ordner, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%w: %v", ErrOrdner, err)
		}
	}
	// Erneut prüfen: kein Link, ein Ordner (zwischen Plan und Ausführung).
	if err := PruefeOrdner(r.ordner); err != nil {
		return err
	}
	r.raeumeTemp()
	// Der Plan umfasst den ganzen Katalog: Gemerktes davor ist überholt.
	if len(r.info.Liste.Ausstehend) > 0 {
		r.info.Liste.Ausstehend = nil
		r.schreibe()
	}
	var abbruch error
	for i, a := range r.plan.Aktionen {
		if abbruch == nil {
			abbruch = r.ctx.Err()
		}
		if abbruch != nil {
			r.res.Aktionen = append(r.res.Aktionen, AktionErgebnis{Aktion: a, Uebersprungen: true, Text: "abgebrochen"})
			continue
		}
		r.fort(Fortschritt{Schritt: i + 1, Schritte: len(r.plan.Aktionen), Aktion: a, Gesamt: -1})
		ae := r.eins(i, a)
		if !ae.Ok && !ae.Uebersprungen && !ae.Gesperrt {
			r.scheitert[a.ID] = true
		}
		if ae.Uebersprungen {
			r.scheitert[a.ID] = true
		}
		if !ae.Ok && !ae.Gesperrt && ae.Text != "" {
			r.res.Fehler = append(r.res.Fehler, a.Name+": "+ae.Text)
		}
		r.res.Aktionen = append(r.res.Aktionen, ae)
		if errors.Is(r.ctx.Err(), context.Canceled) || errors.Is(r.ctx.Err(), context.DeadlineExceeded) {
			abbruch = r.ctx.Err()
		}
	}
	return abbruch
}

// eins führt eine Aktion aus.
func (r *lauf) eins(i int, a Aktion) AktionErgebnis {
	m := r.idx[a.ID]
	// Wer auf eine gescheiterte Abhängigkeit baut, wird nicht installiert:
	// Fabric startet ohne sie nicht.
	if m != nil && (a.Art == AktionInstallieren || a.Art == AktionAktualisieren || a.Art == AktionEinschalten) {
		for _, d := range m.AbhaengigVon {
			if r.scheitert[d] {
				return AktionErgebnis{Aktion: a, Uebersprungen: true,
					Text: "übersprungen: " + idxName(r.idx, d) + " ließ sich nicht installieren, und ohne sie startet Minecraft nicht"}
			}
		}
	}
	ok := func(text string) AktionErgebnis { return AktionErgebnis{Aktion: a, Ok: true, Text: text} }
	fehl := func(err error) AktionErgebnis {
		if istGesperrt(err) {
			return AktionErgebnis{Aktion: a, Gesperrt: true, Text: "Die Datei ist gesperrt (läuft Minecraft?)."}
		}
		return AktionErgebnis{Aktion: a, Text: err.Error()}
	}
	pfad := func(n string) string { return filepath.Join(r.ordner, n) }

	switch a.Art {
	case AktionInstallieren, AktionAktualisieren:
		if m == nil {
			return fehl(errors.New("Eintrag fehlt im Katalog"))
		}
		tmp, err := r.v.laden(r.ctx, r.ordner, *m, func(done, total int64) {
			r.fort(Fortschritt{Schritt: i + 1, Schritte: len(r.plan.Aktionen), Aktion: a, Bytes: done, Gesamt: total})
		})
		if err != nil {
			return fehl(err)
		}
		if a.Art == AktionAktualisieren {
			// Die alte Datei muss weg sein, bevor die neue gilt (zwei Jars
			// derselben Mod starten nicht). Nur die eigene, nur bei gleichem Hash.
			if err := r.entferneEigene(a.ID, a.Von); err != nil {
				os.Remove(tmp)
				return fehl(err)
			}
		}
		if err := r.v.plaziere(tmp, pfad(a.Datei)); err != nil {
			os.Remove(tmp)
			if a.Art == AktionAktualisieren {
				r.info.Liste.entferne(a.ID) // die alte Datei ist weg
				r.schreibe()
			}
			return fehl(fmt.Errorf("die Datei %s lässt sich nicht anlegen: %w", a.Datei, err))
		}
		r.info.Liste.setze(ListenEintrag{ID: m.ID, ModID: m.ModID, Version: m.Version, SHA512: m.SHA512, Datei: a.Datei, Modus: ModusEigen, Zeit: r.v.jetzt().UTC()})
		if err := r.schreibe(); err != nil {
			// Ohne Eintrag wäre die Datei eine Waise: zurücknehmen.
			os.Remove(pfad(a.Datei))
			r.info.Liste.entferne(a.ID)
			return fehl(err)
		}
		if a.Art == AktionAktualisieren {
			return ok("aktualisiert auf " + m.Version)
		}
		return ok("installiert (" + m.Version + ")")

	case AktionAusschalten:
		von, nach := pfad(a.Von), pfad(a.Datei)
		if err := r.pruefeEigen(a.ID, von); err != nil {
			return fehl(err)
		}
		if _, err := os.Lstat(nach); err == nil {
			return fehl(fmt.Errorf("%s gibt es schon; Wanderwelt überschreibt nichts", a.Datei))
		}
		if err := r.v.rename(von, nach); err != nil {
			if istGesperrt(err) {
				r.info.Liste.merkeAusstehend(Ausstehend{Art: AktionAusschalten, ID: a.ID, Datei: baseOhneAus(a.Von), Zeit: r.v.jetzt().UTC()})
				r.schreibe()
			}
			return fehl(err)
		}
		return ok("ausgeschaltet")

	case AktionEinschalten:
		von, nach := pfad(a.Von), pfad(a.Datei)
		if err := r.pruefeEigen(a.ID, von); err != nil {
			return fehl(err)
		}
		if _, err := os.Lstat(nach); err == nil {
			return fehl(fmt.Errorf("%s gibt es schon; Wanderwelt überschreibt nichts", a.Datei))
		}
		if err := r.v.rename(von, nach); err != nil {
			return fehl(err)
		}
		return ok("eingeschaltet")

	case AktionEntfernen:
		if err := r.entferneEigene(a.ID, a.Von); err != nil {
			if istGesperrt(err) {
				r.info.Liste.merkeAusstehend(Ausstehend{Art: AktionEntfernen, ID: a.ID, Datei: baseOhneAus(a.Von), Zeit: r.v.jetzt().UTC()})
				r.schreibe()
			}
			return fehl(err)
		}
		r.info.Liste.entferne(a.ID)
		if err := r.schreibe(); err != nil {
			return fehl(err)
		}
		return ok("entfernt")

	case AktionMitnutzen:
		m := r.idx[a.ID]
		if m == nil || !api.ValidModFileName(baseOhneAus(a.Von)) {
			return ok("")
		}
		r.info.Liste.setze(ListenEintrag{ID: m.ID, ModID: m.ModID, Version: kurz(a.Version), SHA512: m.SHA512, Datei: baseOhneAus(a.Von), Modus: ModusMitgenutzt, Zeit: r.v.jetzt().UTC()})
		if err := r.schreibe(); err != nil {
			return fehl(err)
		}
		return ok("bereits vorhanden, wird mitgenutzt")

	case AktionVergessen:
		r.info.Liste.entferne(a.ID)
		if err := r.schreibe(); err != nil {
			return fehl(err)
		}
		return ok("nicht mehr verwaltet; die Datei bleibt")
	}
	return fehl(fmt.Errorf("unbekannte Aktion %q", a.Art))
}

func baseOhneAus(n string) string {
	if strings.HasSuffix(strings.ToLower(n), AusEndung) {
		return n[:len(n)-len(AusEndung)]
	}
	return n
}

func (r *lauf) schreibe() error {
	return r.v.schreibeListe(r.ordner, &r.info)
}

// pruefeEigen stellt sicher, dass die Datei pfad zur ID gehört: Listeneintrag
// (eigen) vorhanden, Dateiname gleich, Inhalt (Hash) gleich dem Eintrag.
func (r *lauf) pruefeEigen(id, pfad string) error {
	l := r.info.Liste.eintrag(id)
	if l == nil || l.Modus != ModusEigen {
		return fmt.Errorf("%s gehört nicht zu Wanderwelt; sie wird nicht angefasst", filepath.Base(pfad))
	}
	if !gleich(baseOhneAus(filepath.Base(pfad)), l.Datei) {
		return fmt.Errorf("%s steht nicht in der Verwaltungsliste; sie wird nicht angefasst", filepath.Base(pfad))
	}
	fi, err := os.Lstat(pfad)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s ist keine normale Datei", filepath.Base(pfad))
	}
	h, err := HashDatei(pfad)
	if err != nil {
		return err
	}
	if h != l.SHA512 {
		return fmt.Errorf("%s wurde verändert (Hash weicht von der Verwaltungsliste ab); sie wird nicht angefasst", filepath.Base(pfad))
	}
	return nil
}

// entferneEigene löscht die eigene Datei (an und/oder aus) zur ID, nur mit
// passendem Hash. Ist keine mehr da, ist es gut.
func (r *lauf) entferneEigene(id, von string) error {
	l := r.info.Liste.eintrag(id)
	if l == nil || l.Modus != ModusEigen {
		return fmt.Errorf("%s gehört nicht zu Wanderwelt; sie wird nicht angefasst", von)
	}
	for _, n := range []string{l.Datei, l.Datei + AusEndung} {
		p := filepath.Join(r.ordner, n)
		if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if err := r.pruefeEigen(id, p); err != nil {
			return err
		}
		if err := r.v.remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// raeumeTemp löscht alte Temp-Dateien (.wanderwelt-*.tmp, älter als
// veralteteTemp): Reste eines abgebrochenen Downloads. Nur normale Dateien
// mit genau diesem Namensmuster.
func (r *lauf) raeumeTemp() {
	es, err := os.ReadDir(r.ordner)
	if err != nil {
		return
	}
	for _, e := range es {
		n := e.Name()
		if !strings.HasPrefix(n, TempVorsatz) || !strings.HasSuffix(n, TempNachsatz) {
			continue
		}
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() || r.v.jetzt().Sub(fi.ModTime()) < veralteteTemp {
			continue
		}
		os.Remove(filepath.Join(r.ordner, n))
	}
}

// plaziere legt tmp als ziel ab, ohne eine vorhandene Datei zu
// überschreiben: ein harter Link schlägt bei vorhandenem Ziel fehl (atomar);
// ist er nicht möglich (Dateisystem), prüft es und benennt dann um.
func (v *Verwalter) plaziere(tmp, ziel string) error {
	link := v.Link
	if link == nil {
		link = os.Link
	}
	if _, err := os.Lstat(ziel); err == nil {
		return fs.ErrExist
	}
	err := link(tmp, ziel)
	if err == nil {
		os.Remove(tmp)
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return fs.ErrExist
	}
	if _, err := os.Lstat(ziel); err == nil {
		return fs.ErrExist
	}
	return v.rename(tmp, ziel)
}

// laden lädt den Eintrag m in eine Temp-Datei im Ordner und prüft ihn:
// Größe (höchstens die des Katalogs bzw. MaxClientModBytes), SHA-512, und dass
// die Jar die erwartete Mod-ID enthält. Netzfehler werden mit Wartezeit
// wiederholt, Fehler mit Dauerhaft nicht. Ergebnis ist der Pfad der
// geprüften Temp-Datei; bei jedem Fehler bleibt nichts liegen.
func (v *Verwalter) laden(ctx context.Context, ordner string, m api.ClientMod, fort func(done, total int64)) (string, error) {
	if v.Holer == nil {
		return "", Dauerhaft(errors.New("Download ist nicht eingerichtet"))
	}
	versuche := v.Versuche
	if versuche <= 0 {
		versuche = 3
	}
	var err error
	wartezeit := time.Second
	for n := 1; n <= versuche; n++ {
		var tmp string
		tmp, err = v.ladeEinmal(ctx, ordner, m, fort)
		if err == nil {
			return tmp, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(err, ErrDauerhaft) || n == versuche {
			break
		}
		if serr := v.schlaf(ctx, wartezeit); serr != nil {
			return "", serr
		}
		wartezeit *= 3
	}
	return "", fmt.Errorf("Download von %s fehlgeschlagen: %w", m.Name, err)
}

func (v *Verwalter) ladeEinmal(ctx context.Context, ordner string, m api.ClientMod, fort func(done, total int64)) (tmpName string, err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	body, total, err := v.Holer.Hole(ctx, m)
	if err != nil {
		return "", err
	}
	defer body.Close()

	limit := api.MaxClientModBytes
	if m.Size > 0 {
		limit = m.Size
		if total >= 0 && total != m.Size {
			return "", Dauerhaft(fmt.Errorf("der Anbieter meldet %d Bytes, erwartet %d", total, m.Size))
		}
	} else if total > limit {
		return "", Dauerhaft(fmt.Errorf("Datei größer als %d MiB", limit>>20))
	}

	tmp, err := os.CreateTemp(ordner, TempVorsatz+"*"+TempNachsatz)
	if err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()

	stall := v.Stall
	if stall <= 0 {
		stall = 60 * time.Second
	}
	timer := time.AfterFunc(stall, func() { cancel(fmt.Errorf("%v lang keine Daten", stall)) })
	defer timer.Stop()

	h := sha512.New()
	buf := make([]byte, 64<<10)
	var done int64
	fort(0, total)
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			if done+int64(n) > limit {
				return "", Dauerhaft(fmt.Errorf("Download größer als erlaubt (%d Bytes)", limit))
			}
			timer.Reset(stall)
			if _, werr := tmp.Write(buf[:n]); werr != nil {
				return "", werr
			}
			h.Write(buf[:n])
			done += int64(n)
			fort(done, total)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if c := context.Cause(ctx); c != nil {
				rerr = c
			}
			return "", rerr
		}
	}
	if total >= 0 && done != total {
		return "", fmt.Errorf("Download unvollständig (%d von %d Bytes)", done, total)
	}
	if m.Size > 0 && done != m.Size {
		return "", Dauerhaft(fmt.Errorf("Größe stimmt nicht: %d Bytes, erwartet %d", done, m.Size))
	}
	if done == 0 {
		return "", Dauerhaft(errors.New("leere Datei"))
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != m.SHA512 {
		return "", Dauerhaft(fmt.Errorf("Hash stimmt nicht (SHA-512 %s…, erwartet %s…)", got[:12], m.SHA512[:12]))
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	info, err := LiesJar(tmp.Name())
	if err != nil {
		return "", Dauerhaft(fmt.Errorf("die geladene Datei ist keine brauchbare Mod: %w", err))
	}
	if info.ModID != m.ModID {
		return "", Dauerhaft(fmt.Errorf("die geladene Datei enthält die Mod %q statt %q", info.ModID, m.ModID))
	}
	ok = true
	return tmp.Name(), nil
}
