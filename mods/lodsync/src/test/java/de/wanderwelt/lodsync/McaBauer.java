package de.wanderwelt.lodsync;

import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Map;
import java.util.TreeMap;

/** Baut kleine .mca-Dateien fuer Tests (je Chunk ein Sektor-Block, beliebige Nutzdaten). */
final class McaBauer {
	record Chunk(int lokalX, int lokalZ, int zeit, int version, byte[] daten) {
	}

	private McaBauer() {
	}

	/** Schreibt {@code r.<rx>.<rz>.mca} in den Ordner; Daten gehen je Chunk in eigene Sektoren. */
	static Path schreibe(Path ordner, int rx, int rz, Chunk... chunks) throws IOException {
		Map<Integer, Chunk> nachIndex = new TreeMap<>();
		int sektoren = 2;
		for (Chunk c : chunks) {
			nachIndex.put(c.lokalX() + c.lokalZ() * 32, c);
			sektoren += (c.daten().length + 5 + 4095) / 4096;
		}
		ByteBuffer b = ByteBuffer.allocate(sektoren * 4096);
		int sektor = 2;
		for (Map.Entry<Integer, Chunk> e : nachIndex.entrySet()) {
			Chunk c = e.getValue();
			int n = (c.daten().length + 5 + 4095) / 4096;
			b.putInt(e.getKey() * 4, (sektor << 8) | n);
			b.putInt(4096 + e.getKey() * 4, c.zeit());
			b.position(sektor * 4096);
			b.putInt(c.daten().length + 1);
			b.put((byte) c.version());
			b.put(c.daten());
			sektor += n;
		}
		Path datei = ordner.resolve("r." + rx + "." + rz + ".mca");
		Files.write(datei, b.array());
		return datei;
	}

	/** Nutzdaten, die aus Koordinaten und Zeit ableitbar sind (zum Pruefen der Auslieferung). */
	static byte[] nutz(int chunkX, int chunkZ, int zeit, int laenge) {
		byte[] d = new byte[laenge];
		for (int i = 0; i < laenge; i++) {
			d[i] = (byte) (chunkX * 31 + chunkZ * 17 + zeit * 7 + i);
		}
		return d;
	}
}
