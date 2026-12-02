package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertNull;

import java.io.File;
import java.nio.file.Path;
import org.junit.jupiter.api.Test;

class WeltOrdnerTest {
	private static File pfad(String spiel, String server, String dim) {
		return Path.of(spiel, "Distant_Horizons_server_data", server, dim).toFile();
	}

	@Test
	void kennungIstSechzehnStellenKleinMitFuehrendenNullen() {
		assertEquals("0000000000000000", WeltOrdner.kennung(0L));
		assertEquals("00000000000000ab", WeltOrdner.kennung(0xabL));
		assertEquals("ffffffffffffffff", WeltOrdner.kennung(-1L));
		assertEquals("8000000000000000", WeltOrdner.kennung(Long.MIN_VALUE));
		assertEquals("0123456789abcdef", WeltOrdner.kennung(0x0123456789abcdefL));
	}

	@Test
	void kurzzeigtNurSechsStellen() {
		assertEquals("012345...", WeltOrdner.kurz(0x0123456789abcdefL));
		assertEquals(9, WeltOrdner.kurz(1L).length());
	}

	@Test
	void serverOrdnerBekommtKennungDimensionBleibt() {
		File neu = WeltOrdner.mitKennung(pfad("C:\\Users\\Leon", "Mein+Server", "minecraft@@overworld"), 0xabL);
		assertEquals(pfad("C:\\Users\\Leon", "Mein+Server@00000000000000ab", "minecraft@@overworld"), neu);
	}

	@Test
	void windowsPfadMitLeerzeichenUndUmlauten() {
		String spiel = "C:\\Users\\Leon Eisenbl\u00e4tter\\AppData\\Roaming\\.minecraft";
		File neu = WeltOrdner.mitKennung(pfad(spiel, "Wanderwelt%C3%9Cberland", "minecraft@@the_nether"), -2L);
		assertEquals(pfad(spiel, "Wanderwelt%C3%9Cberland@fffffffffffffffe", "minecraft@@the_nether"), neu);
	}

	@Test
	void sonderzeichenImSpielordnerStoerenNicht() {
		File aktuell = pfad("D:\\Spiele (x86)\\mc & mehr\\.minecraft", "A+B%2C", "minecraft@@overworld");
		File neu = WeltOrdner.mitKennung(aktuell, 1L);
		assertEquals("A+B%2C@0000000000000001", neu.getParentFile().getName());
		assertEquals("minecraft@@overworld", neu.getName());
		assertEquals(aktuell.getParentFile().getParentFile(), neu.getParentFile().getParentFile());
	}

	@Test
	void nurDieExakteFormGilt() {
		// DATEN_ORDNER weiter oben im Pfad zaehlt nicht: es muss genau <daten>/<server>/<dim> sein
		assertNull(WeltOrdner.mitKennung(Path.of("x", "Distant_Horizons_server_data", "srv", "dim", "extra").toFile(), 1L));
		assertNull(WeltOrdner.mitKennung(Path.of("x", "Distant_Horizons_server_data", "dim").toFile(), 1L));
	}

	@Test
	void unerwarteteStrukturenGebenNull() {
		assertNull(WeltOrdner.mitKennung(null, 1L));
		assertNull(WeltOrdner.mitKennung(new File("dim"), 1L));
		assertNull(WeltOrdner.mitKennung(Path.of("a", "b", "c").toFile(), 1L));
		// Einzelspieler: <Save>/data/distant_horizons/...
		assertNull(WeltOrdner.mitKennung(Path.of("C:\\Users\\x\\saves\\Welt\\data\\distant_horizons", "minecraft@@overworld").toFile(), 1L));
		// Gross-/Kleinschreibung des DH-Ordners ist fest
		assertNull(WeltOrdner.mitKennung(Path.of("x", "distant_horizons_server_data", "srv", "dim").toFile(), 1L));
	}

	@Test
	void reinePfadformKenntKeinenReplayFilter() {
		// Replay erkennt der Hook (keine Server-Verbindung), nicht die Pfadfunktion.
		assertEquals(pfad("x", "REPLAY@0000000000000002", "d"), WeltOrdner.mitKennung(pfad("x", "REPLAY", "d"), 2L));
	}

	@Test
	void verschiedeneSeedsGebenVerschiedenePfadeGleicherSeedGleichenPfad() {
		File a = pfad("x", "s", "d");
		assertNotEquals(WeltOrdner.mitKennung(a, 1L), WeltOrdner.mitKennung(a, 2L));
		assertEquals(WeltOrdner.mitKennung(a, 7L), WeltOrdner.mitKennung(a, 7L));
	}

	@Test
	void verschiedeneDimensionenEinerWeltTeilenSichDenWeltOrdner() {
		File ow = WeltOrdner.mitKennung(pfad("x", "s", "minecraft@@overworld"), 5L);
		File ne = WeltOrdner.mitKennung(pfad("x", "s", "minecraft@@the_nether"), 5L);
		assertEquals(ow.getParentFile(), ne.getParentFile());
		assertNotEquals(ow, ne);
	}

	@Test
	void nichtAufDerPlatteAngelegt() {
		File neu = WeltOrdner.mitKennung(pfad("C:\\gibt\\es\\nicht", "s", "d"), 3L);
		assertFalse(neu.exists());
		assertFalse(neu.getParentFile().exists());
	}
}
