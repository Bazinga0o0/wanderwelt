package lod

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
)

// Format der .mca-Regionsdatei (Anvil): 4096-Byte-Sektoren. Sektor 0 hat 1024
// Ortseinträge zu je 4 Byte (3 Byte Sektor-Offset ab Dateianfang, 1 Byte
// Sektorzahl; 0 = Platz leer), Sektor 1 hat 1024 Zeitstempel (4 Byte, Sekunden).
// Der Platz eines Chunks ist x + 32*z (x, z innerhalb der Region). Ein
// Chunk-Datensatz beginnt am Sektor-Offset: 4 Byte Länge (zählt das
// Kompressionsbyte mit), 1 Byte Kompressionstyp, Länge-1 Byte Daten; er muss
// in seine Sektoren passen. Die Daten gehen unverändert (komprimiert) hinaus.
const (
	sektor    = 4096
	kopfBytes = 2 * sektor
	plaetze   = 1024

	// kompExtern: gesetztes Bit 7 im Kompressionstyp heißt, die Daten liegen in
	// einer eigenen c.X.Z.mcc-Datei (Chunk über 1 MiB). Diese Dateien gehören
	// nicht zu den Regionsdateien des Standes; solche Chunks werden ausgelassen.
	kompExtern = 0x80
)

// ErrKopfKaputt: Die Regionsdatei hat keinen lesbaren Kopf (zu kurz).
var ErrKopfKaputt = errors.New("Regionsdatei hat keinen vollständigen Kopf (kürzer als 8192 Byte)")

// kopf ist der gelesene Kopf einer Regionsdatei.
type kopf struct {
	ort  [plaetze]uint32
	zeit [plaetze]uint32
}

// parseKopf liest die ersten kopfBytes einer Regionsdatei.
func parseKopf(b []byte) (*kopf, error) {
	if len(b) < kopfBytes {
		return nil, ErrKopfKaputt
	}
	k := new(kopf)
	for i := range plaetze {
		k.ort[i] = binary.BigEndian.Uint32(b[4*i:])
		k.zeit[i] = binary.BigEndian.Uint32(b[sektor+4*i:])
	}
	return k, nil
}

// leseKopf liest den Kopf aus r (Länge size).
func leseKopf(r io.ReaderAt, size int64) (*kopf, error) {
	if size < kopfBytes {
		return nil, ErrKopfKaputt
	}
	var b [kopfBytes]byte
	if _, err := r.ReadAt(b[:], 0); err != nil {
		return nil, fmt.Errorf("Kopf nicht lesbar: %w", err)
	}
	return parseKopf(b[:])
}

// belegt meldet, ob der Platz einen Chunk haben soll: Sektorzahl und Offset
// gesetzt. Ob der Eintrag stimmig ist, prüft erst ref.
func belegt(ort uint32) bool { return ort != 0 && ort&0xff != 0 }

// zaehleChunks zählt die belegten Plätze (für den Stand).
func (k *kopf) zaehleChunks() int {
	n := 0
	for _, o := range k.ort {
		if belegt(o) {
			n++
		}
	}
	return n
}

// chunkRef ist ein auslieferbarer Platz.
type chunkRef struct {
	index    int    // x + 32*z
	offset   int64  // Byte-Offset des Datensatzes
	sektoren int    // belegte Sektoren laut Kopf
	zeit     uint32 // Zeitstempel
}

// auswahl liefert die Chunks mit Zeitstempel > since (since < 0: alle belegten),
// nach Dateiposition sortiert (sequentielles Lesen). Einträge, die nicht in die
// Datei (Länge size) oder in den Kopf zeigen, zählt verworfen.
func (k *kopf) auswahl(size int64, since int64) (refs []chunkRef, verworfen int) {
	for i, o := range k.ort {
		if !belegt(o) {
			continue
		}
		if since >= 0 && int64(k.zeit[i]) <= since {
			continue
		}
		off, n := int64(o>>8), int(o&0xff)
		if off < 2 || off*sektor+5 > size {
			verworfen++
			continue
		}
		refs = append(refs, chunkRef{index: i, offset: off * sektor, sektoren: n, zeit: k.zeit[i]})
	}
	slices.SortFunc(refs, func(a, b chunkRef) int {
		switch {
		case a.offset < b.offset:
			return -1
		case a.offset > b.offset:
			return 1
		}
		return a.index - b.index
	})
	return refs, verworfen
}

// satz ist ein geprüfter Chunk-Datensatz (ohne Daten) für die Antwort.
type satz struct {
	chunkRef
	laenge uint32 // Feld „Länge“ des Datensatzes (Kompressionsbyte + Daten)
	komp   byte
}

// bytes ist die Größe des Datensatzes in der Antwort.
func (s satz) bytes() int64 { return satzKopf + int64(s.laenge) - 1 }

// satzKopf: int32 x, z, Zeit, Länge und 1 Byte Kompression.
const satzKopf = 17

// pruefeSatz liest Länge und Kompressionsbyte am Platz und prüft sie gegen die
// Sektoren und die Dateigröße. ok ist false für einen kaputten oder (extern
// gelagerten) nicht auslieferbaren Datensatz; extern unterscheidet die Fälle
// für die Zählung.
func pruefeSatz(r io.ReaderAt, size int64, c chunkRef) (s satz, ok, extern bool, err error) {
	var h [5]byte
	if _, err = r.ReadAt(h[:], c.offset); err != nil {
		return satz{}, false, false, fmt.Errorf("Datensatz bei %d nicht lesbar: %w", c.offset, err)
	}
	laenge := binary.BigEndian.Uint32(h[:4])
	komp := h[4]
	if laenge < 1 || int64(laenge)+4 > int64(c.sektoren)*sektor || c.offset+4+int64(laenge) > size {
		return satz{}, false, false, nil
	}
	if komp&kompExtern != 0 {
		return satz{}, false, true, nil
	}
	if komp == 0 {
		return satz{}, false, false, nil
	}
	return satz{chunkRef: c, laenge: laenge, komp: komp}, true, false, nil
}
