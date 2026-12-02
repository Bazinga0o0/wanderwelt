package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.ArrayList;
import java.util.List;
import org.junit.jupiter.api.Test;

class RegionStromTest {
	private static final int MAX = 2 * 1024 * 1024;

	/** Ein Datensatz nach dem Vertrag (Big Endian). */
	private static byte[] satz(int cx, int cz, int zeit, int laenge, int komp, byte[] daten) throws IOException {
		ByteArrayOutputStream b = new ByteArrayOutputStream();
		DataOutputStream o = new DataOutputStream(b);
		o.writeInt(cx);
		o.writeInt(cz);
		o.writeInt(zeit);
		o.writeInt(laenge);
		o.writeByte(komp);
		o.write(daten);
		return b.toByteArray();
	}

	private static byte[] satz(int cx, int cz, int zeit, byte[] daten) throws IOException {
		return satz(cx, cz, zeit, daten.length + 1, 2, daten);
	}

	private static byte[] cat(byte[]... teile) {
		ByteArrayOutputStream b = new ByteArrayOutputStream();
		for (byte[] t : teile) {
			b.writeBytes(t);
		}
		return b.toByteArray();
	}

	/** Sammelt die gelieferten Chunks. */
	private static final class Sammler implements RegionStrom.Handler {
		final List<QuellChunk> chunks = new ArrayList<>();
		boolean wollen = true;
		int maxSaetze = Integer.MAX_VALUE;

		@Override
		public boolean wollen(int x, int z, long zeit) {
			return wollen;
		}

		@Override
		public boolean satz(QuellChunk c) {
			chunks.add(c);
			return true;
		}

		@Override
		public boolean weiter() {
			return chunks.size() < maxSaetze;
		}
	}

	private static RegionStrom.Ergebnis lesen(byte[] roh, int rx, int rz, long since, Sammler s) throws Exception {
		return RegionStrom.lesen(new ByteArrayInputStream(roh), rx, rz, since, MAX, 1L << 30, s);
	}

	@Test
	void gueltigerStromWirdBigEndianGelesen() throws Exception {
		byte[] a = {1, 2, 3};
		byte[] b = {9};
		byte[] roh = cat(satz(-31, 33, 0x01020304, a), satz(-32, 32, 0x80000001, b));
		Sammler s = new Sammler();
		RegionStrom.Ergebnis e = lesen(roh, -1, 1, 0, s);
		assertEquals(2, s.chunks.size());
		QuellChunk c0 = s.chunks.get(0);
		assertEquals(-31, c0.chunkX());
		assertEquals(33, c0.chunkZ());
		assertEquals(0x01020304L, c0.zeit());
		assertEquals(2, c0.roh().version());
		assertArrayEquals(a, c0.roh().daten());
		assertEquals(0x80000001L, s.chunks.get(1).zeit(), "Zeitstempel ist vorzeichenlos");
		assertEquals(0x80000001L, e.maxZeit);
		assertEquals(roh.length, e.bytes);
		assertFalse(e.vorzeitig);
	}

	@Test
	void leererStromIstGueltig() throws Exception {
		Sammler s = new Sammler();
		RegionStrom.Ergebnis e = lesen(new byte[0], 0, 0, 0, s);
		assertEquals(0, e.gesehen);
		assertEquals(-1, e.maxZeit);
		assertTrue(s.chunks.isEmpty());
	}

	@Test
	void datenGroesseNullIstErlaubt() throws Exception {
		// laenge 1 = nur das Kompressionsbyte, keine Daten
		Sammler s = new Sammler();
		lesen(satz(0, 0, 5, 1, 3, new byte[0]), 0, 0, 0, s);
		assertEquals(1, s.chunks.size());
		assertEquals(0, s.chunks.get(0).roh().daten().length);
	}

	@Test
	void abgeschnittenInKopfOderDatenIstNetzfehlerNichtProtokollfehler() throws Exception {
		byte[] ganz = cat(satz(0, 0, 5, new byte[] {1, 2, 3, 4, 5}), satz(1, 0, 6, new byte[] {7, 8, 9}));
		for (int schnitt : new int[] {3, 10, 16, 18, ganz.length - 2, ganz.length - 1}) {
			byte[] kurz = java.util.Arrays.copyOf(ganz, schnitt);
			IOException e = assertThrows(IOException.class, () -> lesen(kurz, 0, 0, 0, new Sammler()), "Schnitt bei " + schnitt);
			assertFalse(e instanceof RegionStrom.ProtokollFehler, "abgeschnitten ist wiederholbar: Schnitt " + schnitt);
		}
	}

	@Test
	void sauberesEndeAnSatzgrenzeIstKeinFehler() throws Exception {
		byte[] ganz = cat(satz(0, 0, 5, new byte[] {1}), satz(1, 0, 6, new byte[] {2}));
		Sammler s = new Sammler();
		lesen(ganz, 0, 0, 0, s);
		assertEquals(2, s.chunks.size());
	}

	@Test
	void unplausibleLaengenWerdenOhneAllokationAbgelehnt() throws Exception {
		for (int laenge : new int[] {0, -1, Integer.MIN_VALUE, Integer.MAX_VALUE, MAX + 1, 1_000_000_000}) {
			// nach dem Kopf folgt fast nichts: eine Allokation von "laenge" Bytes waere ein OutOfMemoryError
			byte[] roh = satz(0, 0, 5, laenge, 2, new byte[] {1, 2});
			Sammler s = new Sammler();
			IOException e = assertThrows(RegionStrom.ProtokollFehler.class, () -> lesen(roh, 0, 0, 0, s), "laenge " + laenge);
			assertTrue(e.getMessage().contains("Satzlaenge"), e.getMessage());
			assertTrue(s.chunks.isEmpty());
		}
		// genau die Obergrenze ist noch erlaubt
		Sammler ok = new Sammler();
		lesen(satz(0, 0, 5, MAX, 2, new byte[MAX - 1]), 0, 0, 0, ok);
		assertEquals(1, ok.chunks.size());
	}

	@Test
	void chunkAusserhalbDerRegionWirdAbgelehnt() throws Exception {
		assertThrows(RegionStrom.ProtokollFehler.class, () -> lesen(satz(32, 0, 5, new byte[] {1}), 0, 0, 0, new Sammler()));
		assertThrows(RegionStrom.ProtokollFehler.class, () -> lesen(satz(0, -1, 5, new byte[] {1}), 0, 0, 0, new Sammler()));
		// negative Region: -1 umfasst -32..-1
		lesen(satz(-1, -32, 5, new byte[] {1}), -1, -1, 0, new Sammler());
		assertThrows(RegionStrom.ProtokollFehler.class, () -> lesen(satz(0, -1, 5, new byte[] {1}), -1, -1, 0, new Sammler()));
	}

	@Test
	void doppelterChunkWirdAbgelehnt() throws Exception {
		byte[] roh = cat(satz(1, 1, 5, new byte[] {1}), satz(1, 1, 6, new byte[] {2}));
		assertThrows(RegionStrom.ProtokollFehler.class, () -> lesen(roh, 0, 0, 0, new Sammler()));
	}

	@Test
	void unbekannteKompressionWirdAbgelehnt() throws Exception {
		for (int k : new int[] {0, 5, 99, 127, 128, 0x82, 255}) {
			assertThrows(RegionStrom.ProtokollFehler.class,
				() -> lesen(satz(0, 0, 5, 2, k, new byte[] {1}), 0, 0, 0, new Sammler()), "Kompression " + k);
		}
		for (int k = 1; k <= 4; k++) {
			lesen(satz(0, 0, 5, 2, k, new byte[] {1}), 0, 0, 0, new Sammler());
		}
	}

	@Test
	void gesamtmengeIstBegrenzt() throws Exception {
		byte[] roh = cat(satz(0, 0, 5, new byte[1000]), satz(1, 0, 5, new byte[1000]), satz(2, 0, 5, new byte[1000]));
		assertThrows(RegionStrom.ProtokollFehler.class,
			() -> RegionStrom.lesen(new ByteArrayInputStream(roh), 0, 0, 0, MAX, 2500, new Sammler()));
	}

	@Test
	void sinceFiltertUndSchneidetNichtsAbOderAnderes() throws Exception {
		byte[] roh = cat(satz(0, 0, 100, new byte[] {1}), satz(1, 0, 101, new byte[] {2}), satz(2, 0, 99, new byte[] {3}));
		Sammler s = new Sammler();
		RegionStrom.Ergebnis e = lesen(roh, 0, 0, 100, s);
		assertEquals(1, s.chunks.size(), "nur zeit > since");
		assertEquals(1, s.chunks.get(0).chunkX());
		assertEquals(3, e.gesehen);
		assertEquals(2, e.uebersprungen);
		assertEquals(101, e.maxZeit);
		// since = Zeit des Satzes: derselbe Satz wird nicht geliefert (strikt groesser)
		Sammler s2 = new Sammler();
		lesen(roh, 0, 0, 101, s2);
		assertTrue(s2.chunks.isEmpty());
	}

	@Test
	void ueberspringenLiestWeiterUndAllokiertNicht() throws Exception {
		byte[] roh = cat(satz(0, 0, 100, new byte[5000]), satz(1, 0, 101, new byte[] {2}));
		Sammler s = new Sammler();
		s.wollen = false;
		RegionStrom.Ergebnis e = lesen(roh, 0, 0, 0, s);
		assertTrue(s.chunks.isEmpty());
		assertEquals(2, e.gesehen);
		assertEquals(2, e.uebersprungen);
		// uebersprungener Rest, aber Strom abgeschnitten -> trotzdem Fehler
		byte[] kurz = java.util.Arrays.copyOf(roh, 5000);
		assertThrows(IOException.class, () -> lesen(kurz, 0, 0, 0, s));
	}

	@Test
	void handlerKannVorzeitigBeenden() throws Exception {
		byte[] roh = cat(satz(0, 0, 5, new byte[] {1}), satz(1, 0, 6, new byte[] {2}), satz(2, 0, 7, new byte[] {3}));
		Sammler s = new Sammler();
		s.maxSaetze = 2;
		RegionStrom.Ergebnis e = lesen(roh, 0, 0, 0, s);
		assertEquals(2, s.chunks.size());
		assertTrue(e.vorzeitig);
	}

	@Test
	void stueckweisesLesenBisEinByteFunktioniert() throws Exception {
		byte[] roh = cat(satz(3, 4, 5, new byte[] {1, 2, 3}), satz(5, 4, 6, new byte[] {4, 5}));
		InputStream tropf = new InputStream() {
			int pos;

			@Override
			public int read() {
				return pos < roh.length ? roh[pos++] & 0xFF : -1;
			}

			@Override
			public int read(byte[] b, int off, int len) {
				if (len == 0) {
					return 0;
				}
				int c = read();
				if (c < 0) {
					return -1;
				}
				b[off] = (byte) c;
				return 1;
			}
		};
		Sammler s = new Sammler();
		RegionStrom.lesen(tropf, 0, 0, 0, MAX, 1L << 30, s);
		assertEquals(2, s.chunks.size());
		assertArrayEquals(new byte[] {4, 5}, s.chunks.get(1).roh().daten());
	}

	@Test
	void protokollFehlerIstEineIOException() {
		assertInstanceOf(IOException.class, new RegionStrom.ProtokollFehler("x"));
	}
}
