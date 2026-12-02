package lod

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Ein kleiner NBT-Leser nur für level.dat: gzip, Big Endian; er sucht
// Data.DataVersion (Int) und Data.Version.Name (String) und überspringt alles
// andere ohne es zu halten. Grenzen gegen kaputte Dateien: höchstens
// maxLevelBytes entpackt, Schachtelung höchstens maxNBTTiefe.
const (
	maxLevelBytes = 16 << 20
	maxNBTTiefe   = 64
)

const (
	nbtEnd = iota
	nbtByte
	nbtShort
	nbtInt
	nbtLong
	nbtFloat
	nbtDouble
	nbtByteArray
	nbtString
	nbtList
	nbtCompound
	nbtIntArray
	nbtLongArray
)

var errNBT = errors.New("level.dat ist kein gültiges NBT")

// levelInfo: was aus level.dat gebraucht wird (0 / "": nicht gefunden).
type levelInfo struct {
	dataVersion int
	mcVersion   string
}

type nbtReader struct {
	r   *bufio.Reader
	err error
}

func (n *nbtReader) fail(err error) {
	if n.err == nil {
		n.err = err
	}
}

func (n *nbtReader) bytes(k int) []byte {
	if n.err != nil {
		return nil
	}
	b := make([]byte, k)
	if _, err := io.ReadFull(n.r, b); err != nil {
		n.fail(fmt.Errorf("%w: %v", errNBT, err))
		return nil
	}
	return b
}

func (n *nbtReader) skip(k int64) {
	if n.err != nil {
		return
	}
	if _, err := io.CopyN(io.Discard, n.r, k); err != nil {
		n.fail(fmt.Errorf("%w: %v", errNBT, err))
	}
}

func (n *nbtReader) u8() byte {
	if n.err != nil {
		return 0
	}
	b, err := n.r.ReadByte()
	if err != nil {
		n.fail(fmt.Errorf("%w: %v", errNBT, err))
	}
	return b
}

func (n *nbtReader) u16() int {
	if b := n.bytes(2); b != nil {
		return int(binary.BigEndian.Uint16(b))
	}
	return 0
}

func (n *nbtReader) i32() int32 {
	if b := n.bytes(4); b != nil {
		return int32(binary.BigEndian.Uint32(b))
	}
	return 0
}

func (n *nbtReader) str() string {
	return string(n.bytes(n.u16()))
}

// ueberspringe überspringt die Nutzdaten eines Tags vom Typ t.
func (n *nbtReader) ueberspringe(t byte, tiefe int) {
	if tiefe > maxNBTTiefe {
		n.fail(fmt.Errorf("%w: zu tief verschachtelt", errNBT))
		return
	}
	switch t {
	case nbtByte:
		n.skip(1)
	case nbtShort:
		n.skip(2)
	case nbtInt, nbtFloat:
		n.skip(4)
	case nbtLong, nbtDouble:
		n.skip(8)
	case nbtByteArray:
		n.skip(int64(max(n.i32(), 0)))
	case nbtString:
		n.skip(int64(n.u16()))
	case nbtIntArray:
		n.skip(4 * int64(max(n.i32(), 0)))
	case nbtLongArray:
		n.skip(8 * int64(max(n.i32(), 0)))
	case nbtList:
		et := n.u8()
		cnt := n.i32()
		for i := int32(0); i < cnt && n.err == nil; i++ {
			if et == nbtEnd {
				n.fail(fmt.Errorf("%w: Liste ohne Elementtyp", errNBT))
				return
			}
			n.ueberspringe(et, tiefe+1)
		}
	case nbtCompound:
		for n.err == nil {
			et := n.u8()
			if et == nbtEnd {
				return
			}
			n.skip(int64(n.u16()))
			n.ueberspringe(et, tiefe+1)
		}
	default:
		n.fail(fmt.Errorf("%w: unbekannter Tag %d", errNBT, t))
	}
}

// compound liest die Einträge eines Compounds; visit bekommt Typ und Namen und
// muss die Nutzdaten lesen oder zurückgeben, dass sie zu überspringen sind.
func (n *nbtReader) compound(tiefe int, visit func(t byte, name string) (gelesen bool)) {
	for n.err == nil {
		t := n.u8()
		if t == nbtEnd || n.err != nil {
			return
		}
		name := n.str()
		if n.err != nil {
			return
		}
		if !visit(t, name) {
			n.ueberspringe(t, tiefe+1)
		}
	}
}

// leseLevel liest level.dat (gzip oder unkomprimiert).
func leseLevel(r io.Reader) (levelInfo, error) {
	br := bufio.NewReader(r)
	var src io.Reader = br
	if head, err := br.Peek(2); err == nil && head[0] == 0x1f && head[1] == 0x8b {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return levelInfo{}, fmt.Errorf("%w: gzip: %v", errNBT, err)
		}
		defer zr.Close()
		src = zr
	}
	n := &nbtReader{r: bufio.NewReader(io.LimitReader(src, maxLevelBytes))}
	var info levelInfo
	if t := n.u8(); t != nbtCompound {
		return levelInfo{}, fmt.Errorf("%w: Wurzel ist kein Compound", errNBT)
	}
	n.skip(int64(n.u16())) // Name der Wurzel
	n.compound(0, func(t byte, name string) bool {
		if t != nbtCompound || name != "Data" {
			return false
		}
		n.compound(1, func(t byte, name string) bool {
			switch {
			case t == nbtInt && name == "DataVersion":
				info.dataVersion = int(n.i32())
				return true
			case t == nbtCompound && name == "Version":
				n.compound(2, func(t byte, name string) bool {
					if t == nbtString && name == "Name" {
						info.mcVersion = n.str()
						return true
					}
					return false
				})
				return true
			}
			return false
		})
		return true
	})
	if n.err != nil {
		// Teilergebnis behalten: was gefunden wurde, ist gültig gelesen.
		return info, n.err
	}
	return info, nil
}
