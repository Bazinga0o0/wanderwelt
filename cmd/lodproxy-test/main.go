// Command lodproxy-test ist ein TESTWERKZEUG (nicht Teil des Releases): Es führt den
// lokalen Weiterleiter des Starters (internal/starter/lodproxy) gegen einen
// Koordinator-Ersatz aus, nämlich cmd/lodtest-harness (der den Bearer des
// Starters in die tunneld-Identität übersetzt). So lässt sich die lodsync-Mod
// (quelle_typ "starter") ohne Mini-Server und ohne echten Starter prüfen.
//
//	go run ./cmd/lodtest-harness -dir <leer> -quelle <ordner> -level <level.dat> -adresse 127.0.0.1:25610
//	go run ./cmd/lodproxy-test -koord http://127.0.0.1:8780 -token testtoken-1 -datei <ordner>/lodsync-starter.json
//
// Mit -pruefen läuft zusätzlich eine Selbstprüfung (falsches/fehlendes
// Geheimnis wird abgewiesen, alle Regionen des Standes kommen vollständig an)
// und das Programm endet danach; sonst läuft es, bis es beendet wird
// (Strg+C), und löscht dann die Datei wie der Starter.
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/starter/group"
	"github.com/Bazinga0o0/wanderwelt/internal/starter/lodproxy"
)

func main() {
	koord := flag.String("koord", "http://127.0.0.1:8780", "Adresse des Koordinators (lodtest-harness)")
	token := flag.String("token", "testtoken-1", "Bearer des Starters (Konto im lodtest-harness)")
	datei := flag.String("datei", "", "Pfad der Datei für die Mod (Pflicht, z. B. <ordner>/lodsync-starter.json)")
	pruefen := flag.Bool("pruefen", false, "Selbstprüfung gegen den Weiterleiter, dann beenden")
	flag.Parse()
	if *datei == "" {
		fmt.Fprintln(os.Stderr, "lodproxy-test: -datei ist Pflicht")
		os.Exit(2)
	}
	q := &lodproxy.Gruppenquelle{
		Liste: func() []group.Entry {
			return []group.Entry{{ID: "lodtest", Group: &group.Group{Coordinator: *koord, Token: *token}}}
		},
		Gewaehlt: func(string) string { return "" },
	}
	d, err := lodproxy.Starten(lodproxy.DienstOptionen{Aufloeser: q, Datei: *datei})
	if err != nil {
		log.Fatal(err)
	}
	defer d.Beenden()
	log.Printf("Weiterleiter bereit: Port %d, Datei %s (das Geheimnis steht nur in der Datei)", d.Port(), *datei)

	if *pruefen {
		if err := selbstpruefung(d); err != nil {
			d.Beenden()
			log.Fatalf("SELBSTPRÜFUNG FEHLGESCHLAGEN: %v", err)
		}
		log.Printf("SELBSTPRÜFUNG BESTANDEN")
		return
	}
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt)
	<-c
	log.Printf("beendet, Datei wird entfernt")
}

func selbstpruefung(d *lodproxy.Dienst) error {
	// Der Dienst hat die Adresse der Gruppe vielleicht noch nicht abgefragt: warten.
	var raw []byte
	for range 100 {
		b, err := os.ReadFile(d.Datei())
		if err == nil {
			var f lodproxy.Datei
			if json.Unmarshal(b, &f) == nil && len(f.Gruppen) > 0 {
				raw = b
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	var f lodproxy.Datei
	if err := json.Unmarshal(raw, &f); err != nil || len(f.Gruppen) == 0 {
		return fmt.Errorf("die Datei nennt keine Gruppe (Koordinator erreichbar?)")
	}
	log.Printf("Datei: version=%d laeuft=%v port=%d pid=%d gruppen=%d adresse=%s token=<%d Zeichen>", f.Version, f.Laeuft, f.Port, f.PID, len(f.Gruppen), f.Gruppen[0].Adresse, len(f.Token))
	base := "http://127.0.0.1:" + strconv.Itoa(f.Port)
	hc := &http.Client{Timeout: 60 * time.Second}
	get := func(pfad, tok, server string) (*http.Response, error) {
		req, _ := http.NewRequest("GET", base+pfad, nil)
		if tok != "" {
			req.Header.Set(lodproxy.HeaderToken, tok)
		}
		if server != "" {
			req.Header.Set(lodproxy.HeaderServer, server)
		}
		return hc.Do(req)
	}
	adr := f.Gruppen[0].Adresse
	for _, c := range []struct{ name, tok string }{{"ohne Geheimnis", ""}, {"falsches Geheimnis", "falsch"}} {
		resp, err := get("/v1/lod/stand", c.tok, adr)
		if err != nil {
			return err
		}
		resp.Body.Close()
		log.Printf("Prüfung %-20s -> HTTP %d", c.name, resp.StatusCode)
		if resp.StatusCode != http.StatusUnauthorized {
			return fmt.Errorf("%s: HTTP %d statt 401", c.name, resp.StatusCode)
		}
	}
	resp, err := get("/v1/lod/stand", f.Token, "unbekannt.example:1")
	if err != nil {
		return err
	}
	resp.Body.Close()
	log.Printf("Prüfung %-20s -> HTTP %d", "unbekannte Adresse", resp.StatusCode)
	if resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("unbekannte Adresse: HTTP %d statt 404", resp.StatusCode)
	}
	resp, err = get("/v1/me", f.Token, adr)
	if err != nil {
		return err
	}
	resp.Body.Close()
	log.Printf("Prüfung %-20s -> HTTP %d", "anderer Endpunkt", resp.StatusCode)
	if resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("/v1/me: HTTP %d statt 404", resp.StatusCode)
	}

	resp, err = get("/v1/lod/stand", f.Token, adr)
	if err != nil {
		return err
	}
	var stand struct {
		Generation int64  `json:"generation"`
		Epoche     string `json:"epoche"`
		Regionen   []struct {
			X, Z   int
			Chunks int
		} `json:"regionen"`
	}
	err = json.NewDecoder(resp.Body).Decode(&stand)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 {
		return fmt.Errorf("Stand: HTTP %d, %v", resp.StatusCode, err)
	}
	soll, ist, bytesGes := 0, 0, 0
	for _, r := range stand.Regionen {
		soll += r.Chunks
		resp, err := get(fmt.Sprintf("/v1/lod/region/%d/%d?since=0", r.X, r.Z), f.Token, adr)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			return fmt.Errorf("Region %d/%d: HTTP %d, %v", r.X, r.Z, resp.StatusCode, err)
		}
		n, err := zaehle(body)
		if err != nil {
			return fmt.Errorf("Region %d/%d: %v", r.X, r.Z, err)
		}
		ist += n
		bytesGes += len(body)
	}
	log.Printf("Stand: generation=%d, %d Regionen, %d Chunks laut Stand, %d Chunks geliefert (%d Bytes)", stand.Generation, len(stand.Regionen), soll, ist, bytesGes)
	if ist != soll || soll == 0 {
		return fmt.Errorf("Chunks laut Stand %d, geliefert %d", soll, ist)
	}
	return nil
}

// zaehle zählt die Datensätze eines Regionsstroms (int32 chunkX, chunkZ,
// zeitstempel, laenge, uint8 kompression, byte[laenge-1] daten; Big Endian).
func zaehle(b []byte) (int, error) {
	r := bytes.NewReader(b)
	n := 0
	for r.Len() > 0 {
		var h [16]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return n, fmt.Errorf("abgeschnittener Satzkopf: %v", err)
		}
		l := int64(binary.BigEndian.Uint32(h[12:]))
		if l < 1 || l > 2<<20 || int64(r.Len()) < l {
			return n, fmt.Errorf("ungültige Satzlänge %d", l)
		}
		if _, err := r.Seek(l, io.SeekCurrent); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
