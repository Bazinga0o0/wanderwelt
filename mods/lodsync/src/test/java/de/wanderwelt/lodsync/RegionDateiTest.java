package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.file.Files;
import java.nio.file.Path;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

class RegionDateiTest {
	@TempDir
	Path tmp;

	/** Baut eine kleine .mca: Eintraege {lokalIndex, sektor, zeit, version, daten}. */
	private static byte[] mca(int sektoren, Object[]... eintraege) {
		ByteBuffer b = ByteBuffer.allocate(sektoren * 4096);
		for (Object[] e : eintraege) {
			int idx = (Integer) e[0];
			int sektor = (Integer) e[1];
			byte[] daten = (byte[]) e[4];
			b.putInt(idx * 4, (sektor << 8) | 1);
			b.putInt(4096 + idx * 4, (Integer) e[2]);
			b.position(sektor * 4096);
			b.putInt(daten.length + 1);
			b.put((byte) (int) (Integer) e[3]);
			b.put(daten);
		}
		return b.array();
	}

	@Test
	void kopfUndChunkWerdenGelesen() throws IOException {
		Path f = tmp.resolve("r.0.0.mca");
		byte[] daten = {1, 2, 3, 4, 5};
		Files.write(f, mca(3, new Object[] {33, 2, 1_700_000_000, 2, daten}));
		RegionDatei r = RegionDatei.kopfLesen(f);
		assertTrue(r.vorhanden(1, 1));
		assertEquals(1_700_000_000, r.zeit(1, 1));
		assertFalse(r.vorhanden(0, 0));
		RegionDatei.Roh roh = r.chunkLesen(1, 1);
		assertEquals(2, roh.version());
		assertArrayEquals(daten, roh.daten());
		assertNull(r.chunkLesen(0, 0));
	}

	@Test
	void negativeRegionRechnetChunkKoordinatenRichtig() throws IOException {
		Path f = tmp.resolve("r.-1.-2.mca");
		Files.write(f, mca(3, new Object[] {0, 2, 5, 2, new byte[] {9}}));
		QuellIndex idx = QuellIndex.lesen(tmp, new int[1]);
		assertEquals(1, idx.eintraege.size());
		assertEquals(-32, idx.eintraege.get(0).chunkX());
		assertEquals(-64, idx.eintraege.get(0).chunkZ());
		assertEquals(5, idx.eintraege.get(0).zeit());
	}

	@Test
	void externerChunkWirdAusMccGelesen() throws IOException {
		Path f = tmp.resolve("r.1.0.mca");
		// Version 2 mit gesetztem Bit 0x80 = extern, Laenge 1 (nur das Versionsbyte)
		Files.write(f, mca(3, new Object[] {0, 2, 7, 2 | 0x80, new byte[0]}));
		Files.write(tmp.resolve("c.32.0.mcc"), new byte[] {7, 7, 7});
		RegionDatei r = RegionDatei.kopfLesen(f);
		RegionDatei.Roh roh = r.chunkLesen(0, 0);
		assertNotNull(roh);
		assertEquals(2, roh.version());
		assertArrayEquals(new byte[] {7, 7, 7}, roh.daten());
		Files.delete(tmp.resolve("c.32.0.mcc"));
		assertNull(r.chunkLesen(0, 0), "fehlende externe Datei");
	}

	@Test
	void ungueltigeEintraegeGebenNullStattAbsturz() throws IOException {
		Path f = tmp.resolve("r.0.0.mca");
		byte[] k = new byte[3 * 4096];
		ByteBuffer b = ByteBuffer.wrap(k);
		b.putInt(0, (1 << 8) | 1); // Sektor 1 liegt im Kopf
		b.putInt(4096, 10);
		b.putInt(4, (50 << 8) | 1); // ausserhalb der Datei
		b.putInt(4096 + 4, 10);
		b.putInt(8, (2 << 8) | 1); // Laenge groesser als Sektor
		b.putInt(4096 + 8, 10);
		b.putInt(2 * 4096, 999_999);
		b.put(2 * 4096 + 4, (byte) 2);
		Files.write(f, k);
		RegionDatei r = RegionDatei.kopfLesen(f);
		assertNull(r.chunkLesen(0, 0));
		assertNull(r.chunkLesen(1, 0));
		assertNull(r.chunkLesen(2, 0));
	}

	@Test
	void abgeschnittenerKopfIstLeer() throws IOException {
		Path f = tmp.resolve("r.0.0.mca");
		Files.write(f, new byte[100]);
		RegionDatei r = RegionDatei.kopfLesen(f);
		for (int i = 0; i < 1024; i++) {
			assertEquals(0, r.offsets[i]);
		}
	}

	@Test
	void falscherDateinameWirdAbgelehnt() throws IOException {
		Path f = tmp.resolve("x.mca");
		Files.write(f, new byte[8192]);
		assertThrows(IllegalArgumentException.class, () -> RegionDatei.kopfLesen(f));
		assertNull(RegionDatei.regionAusName("r.1.mca"));
		assertNull(RegionDatei.regionAusName("r.1.2.mca.bak"));
		assertArrayEquals(new int[] {-3, 4}, RegionDatei.regionAusName("r.-3.4.mca"));
	}

	@Test
	void quellordnerWirdUnterRegionGefunden() throws IOException {
		Path welt = tmp.resolve("welt");
		Files.createDirectories(welt.resolve("region"));
		Files.write(welt.resolve("region").resolve("r.0.0.mca"), mca(3, new Object[] {0, 2, 5, 2, new byte[] {1}}));
		assertEquals(welt.resolve("region"), QuellIndex.regionOrdner(welt));
		assertEquals(1, QuellIndex.lesen(welt, null).eintraege.size());
		assertNull(QuellIndex.regionOrdner(tmp.resolve("gibtsnicht")));
		assertThrows(IOException.class, () -> QuellIndex.lesen(tmp.resolve("gibtsnicht"), null));
	}

	@Test
	void kaputteDateiZaehltAlsFehlerUndStoertAndereNicht() throws IOException {
		Files.write(tmp.resolve("r.0.0.mca"), mca(3, new Object[] {0, 2, 5, 2, new byte[] {1}}));
		Files.createDirectories(tmp.resolve("r.5.5.mca")); // Verzeichnis statt Datei -> IOException beim Lesen
		int[] fehler = new int[1];
		QuellIndex idx = QuellIndex.lesen(tmp, fehler);
		assertEquals(1, idx.eintraege.size());
		assertEquals(1, fehler[0]);
	}

	@Test
	void zeitstempelMitHohemBitBleibtPositiv() throws IOException {
		Path f = tmp.resolve("r.0.0.mca");
		int zeit = 0x80000001; // ab 2038 als int negativ
		Files.write(f, mca(3, new Object[] {0, 2, zeit, 2, new byte[] {1}}));
		QuellIndex idx = QuellIndex.lesen(tmp, null);
		assertEquals(0x80000001L, idx.eintraege.get(0).zeit());
	}
}
