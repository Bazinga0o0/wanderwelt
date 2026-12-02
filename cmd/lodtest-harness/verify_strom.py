# Testwerkzeug (nicht Teil des Releases): prueft den Binaerstrom von /v1/lod/region/{x}/{z} gegen die Quelldatei.
# Aufruf (python -I): verify_strom.py <strom.bin> <r.X.Z.mca> <X> <Z> [since]
# Vergleicht je Datensatz Koordinaten, Zeitstempel, Laenge, Kompressionsbyte und Daten; Chunks mit .mcc werden
# nicht erwartet. Ausgabe: Zahl der Datensaetze, erwartet, fehlerhaft, fehlend, doppelt.
import struct, sys
bin_path, mca_path, rx, rz = sys.argv[1], sys.argv[2], int(sys.argv[3]), int(sys.argv[4])
since = int(sys.argv[5]) if len(sys.argv) > 5 else -1
src = open(mca_path, 'rb').read()
exp = {}
for i in range(1024):
    loc = struct.unpack_from('>I', src, 4*i)[0]
    ts = struct.unpack_from('>I', src, 4096+4*i)[0]
    if loc == 0: continue
    off = (loc >> 8) * 4096
    ln = struct.unpack_from('>I', src, off)[0]
    comp = src[off+4]
    if comp & 0x80:  # extern
        continue
    if ts > since:
        exp[(rx*32 + i % 32, rz*32 + i // 32)] = (ts, ln, comp, src[off+5:off+4+ln])
b = open(bin_path, 'rb').read()
pos = 0; n = 0; bad = 0; seen = set()
while pos < len(b):
    cx, cz, ts, ln = struct.unpack_from('>iiII', b, pos); comp = b[pos+16]
    data = b[pos+17:pos+16+ln]; pos += 16 + ln; n += 1
    e = exp.get((cx, cz))
    if e is None or e != (ts, ln, comp, data): bad += 1
    seen.add((cx, cz))
print(f"records={n} erwartet={len(exp)} fehlerhaft={bad} fehlend={len(set(exp)-seen)} doppelt={n-len(seen)} bytes_ok={pos==len(b)}")
