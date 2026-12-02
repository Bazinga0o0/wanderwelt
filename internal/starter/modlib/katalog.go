package modlib

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// rueckfallJSON ist der eingebaute Katalog (Stand 2026-12-01, Minecraft 26.2,
// Hashes und Größen von Modrinth): Er gilt nur, wenn der Koordinator keinen
// Abschnitt client_mods im Manifest nennt (älterer Koordinator oder leer).
// Der Eintrag lodsync liegt auf dem Koordinator (wanderwelt:…) und hat hier
// keinen Hash: Er ist „nicht verfügbar, bis der Koordinator ihn nennt“.
//
//go:embed rueckfall.json
var rueckfallJSON []byte

// Rueckfall liefert den eingebauten Katalog (streng gelesen und geprüft).
func Rueckfall() ([]api.ClientMod, error) {
	var roh []json.RawMessage
	if err := json.Unmarshal(rueckfallJSON, &roh); err != nil {
		return nil, fmt.Errorf("eingebauter Katalog: %w", err)
	}
	list, probleme := DekodiereKatalog(roh, false)
	if len(probleme) > 0 {
		return nil, fmt.Errorf("eingebauter Katalog: %s", probleme[0])
	}
	return list, nil
}

// DekodiereKatalog liest rohe JSON-Einträge streng (unbekannte Felder und
// Müll nach dem Eintrag sind Fehler), normalisiert und prüft jeden
// (hashPflicht: sha512 und size nötig) und liefert die gültigen. Jeder
// ungültige Eintrag ergibt einen Text in probleme (fürs Log) und fehlt in
// der Liste; ebenso ein Eintrag, dessen Abhängigkeit fehlt, und doppelte IDs
// oder Mod-IDs.
func DekodiereKatalog(roh []json.RawMessage, hashPflicht bool) (gueltig []api.ClientMod, probleme []string) {
	var list []api.ClientMod
	for i, r := range roh {
		dec := json.NewDecoder(bytes.NewReader(r))
		dec.DisallowUnknownFields()
		var m api.ClientMod
		if err := dec.Decode(&m); err != nil {
			probleme = append(probleme, fmt.Sprintf("client_mods[%d]: %v", i+1, err))
			continue
		}
		if dec.More() {
			probleme = append(probleme, fmt.Sprintf("client_mods[%d]: Text nach dem Eintrag", i+1))
			continue
		}
		list = append(list, api.NormalizeClientMod(m))
	}
	gueltig, p2 := PruefeKatalog(list, hashPflicht)
	return gueltig, append(probleme, p2...)
}

// PruefeKatalog prüft normalisierte Einträge einzeln und als Ganzes und
// liefert die brauchbaren: ungültige, doppelte und solche mit fehlender
// Abhängigkeit (nach und nach) fehlen. Hat der Rest einen Fehler (etwa einen
// Abhängigkeitskreis), ist der ganze Katalog unbrauchbar (nil).
func PruefeKatalog(list []api.ClientMod, hashPflicht bool) (gueltig []api.ClientMod, probleme []string) {
	ids, modIDs := map[string]bool{}, map[string]string{}
	for i, m := range list {
		if len(gueltig) >= api.MaxClientMods {
			probleme = append(probleme, fmt.Sprintf("client_mods[%d] (%s): zu viele Einträge, höchstens %d", i+1, m.ID, api.MaxClientMods))
			continue
		}
		if err := api.ValidateClientMod(m, hashPflicht); err != nil {
			probleme = append(probleme, fmt.Sprintf("client_mods[%d] (%s): %v", i+1, m.ID, err))
			continue
		}
		if ids[m.ID] {
			probleme = append(probleme, fmt.Sprintf("client_mods[%d] (%s): id steht doppelt", i+1, m.ID))
			continue
		}
		if other, ok := modIDs[m.ModID]; ok {
			probleme = append(probleme, fmt.Sprintf("client_mods[%d] (%s): mod_id %q gehört schon zu %q", i+1, m.ID, m.ModID, other))
			continue
		}
		ids[m.ID], modIDs[m.ModID] = true, m.ID
		gueltig = append(gueltig, m)
	}
	// Fehlende Abhängigkeiten: Eintrag entfernen, bis sich nichts mehr ändert.
	for {
		have := map[string]bool{}
		for _, m := range gueltig {
			have[m.ID] = true
		}
		var rest []api.ClientMod
		for _, m := range gueltig {
			fehlt := ""
			for _, d := range m.AbhaengigVon {
				if !have[d] {
					fehlt = d
					break
				}
			}
			if fehlt != "" {
				probleme = append(probleme, fmt.Sprintf("%s: Abhängigkeit %q fehlt im Katalog", m.ID, fehlt))
				continue
			}
			rest = append(rest, m)
		}
		if len(rest) == len(gueltig) {
			break
		}
		gueltig = rest
	}
	check := api.ValidateClientMods
	if !hashPflicht {
		check = api.ValidateClientModsOhneHash
	}
	if err := check(gueltig); err != nil {
		return nil, append(probleme, err.Error())
	}
	return gueltig, probleme
}
