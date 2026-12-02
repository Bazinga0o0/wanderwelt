package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

import io.netty.buffer.Unpooled;
import java.io.File;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.util.List;
import net.minecraft.network.FriendlyByteBuf;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.Test;

class WeltIdTest {
	@AfterEach
	void aufraeumen() {
		WeltIdSpeicher.verwerfen();
	}

	private static File pfad(String server, String dim) {
		return Path.of("C:\\Users\\Leon\\.minecraft", "Distant_Horizons_server_data", server, dim).toFile();
	}

	// ---- Format und Kennung ----

	@Test
	void gueltigeIds() {
		for (String ok : List.of("20261201T120000Z-ab12cd34", "0123456789abcdef0123456789abcdef", "ABCDEFGH", "a_b-c_d-e", "x".repeat(64), "x".repeat(8))) {
			assertTrue(WeltIdKennung.gueltig(ok), ok);
		}
	}

	@Test
	void ungueltigeIds() {
		for (String falsch : List.of("", "abcdefg", "x".repeat(65), "abcd efgh", "abcdefgh\n", "../abcdefg", "ab/cdefgh", "ab\\cdefgh",
			"abcdefg.", "abcdefg\u00e4", "abcdefg\u0000", "abcdefg:1", "abcdefg\u200b", "CON:abcdef", "abcdefg%2e")) {
			assertFalse(WeltIdKennung.gueltig(falsch), falsch);
			assertNull(WeltIdKennung.kennung(falsch), falsch);
		}
		assertFalse(WeltIdKennung.gueltig(null));
		assertNull(WeltIdKennung.kennung(null));
	}

	@Test
	void kennungIstSha256Praefix16HexMitWPraefix() {
		// Vergleichswerte mit Python berechnet: hashlib.sha256(id.encode()).hexdigest()[:16]
		assertEquals("w-9c56cc51b374c3ba", WeltIdKennung.kennung("abcdefgh"));
		assertEquals("w-b9296300e772188d", WeltIdKennung.kennung("20261201T120000Z-ab12cd34"));
	}

	@Test
	void kennungHatImmerGleicheFormUndUnterschiedlicheIdsGebenUnterschiedlicheKennungen() {
		String a = WeltIdKennung.kennung("welt-id-0001");
		String b = WeltIdKennung.kennung("welt-id-0002");
		assertNotEquals(a, b);
		for (String k : List.of(a, b)) {
			assertEquals(18, k.length());
			assertTrue(k.matches("w-[0-9a-f]{16}"), k);
		}
		assertEquals(a, WeltIdKennung.kennung("welt-id-0001"), "deterministisch");
		assertNotEquals(WeltIdKennung.kennung("abcdefgh"), WeltIdKennung.kennung("ABCDEFGH"), "Gross-/Kleinschreibung zaehlt");
	}

	@Test
	void kurzKuerztFuersLog() {
		assertEquals("w-9c56cc...", WeltIdKennung.kurz("w-9c56cc51b374c3ba"));
		assertEquals("w-ab", WeltIdKennung.kurz("w-ab"));
	}

	@Test
	void pfadsicherNurKleinHexMitOderOhnePraefix() {
		assertTrue(WeltIdKennung.pfadsicher("w-9c56cc51b374c3ba"));
		assertTrue(WeltIdKennung.pfadsicher("0123456789abcdef"));
		for (String falsch : List.of("", "w-", "w-9c56cc51b374c3b", "w-9c56cc51b374c3baa", "w-9C56cc51b374c3ba", "w-9c56cc51b374c3bz", "..",
			"../9c56cc51b374c3", "w-9c56cc51b374/3b", "w-9c56cc51b374\\3b", "x-9c56cc51b374c3ba", "w-w-9c56cc51b374", "9c56cc51b374c3ba\n")) {
			assertFalse(WeltIdKennung.pfadsicher(falsch), falsch);
		}
		assertFalse(WeltIdKennung.pfadsicher(null));
	}

	// ---- Pfadbildung ----

	@Test
	void ordnerBekommtWKennungDimensionBleibt() {
		File neu = WeltOrdner.mitKennung(pfad("Mein+Server", "m0cpsj6tu75dg@minecraft@@overworld"), "w-9c56cc51b374c3ba");
		assertEquals(pfad("Mein+Server@w-9c56cc51b374c3ba", "m0cpsj6tu75dg@minecraft@@overworld"), neu);
	}

	@Test
	void unsichereKennungErgibtKeinenPfad() {
		File basis = pfad("Mein+Server", "dim");
		for (String bose : List.of("", "..", "../..", "w-../../../etc", "w-9c56cc51b374c3b/", "abcdefgh", "w-ABCDEF0123456789")) {
			assertNull(WeltOrdner.mitKennung(basis, bose), bose);
		}
		assertNull(WeltOrdner.mitKennung(basis, (String) null));
	}

	@Test
	void seedUeberladungBleibtGleich() {
		assertEquals(pfad("S@00000000000000ab", "d"), WeltOrdner.mitKennung(pfad("S", "d"), 0xabL));
	}

	@Test
	void roheIdKommtNieImPfadVor() {
		String id = "geheime-welt-id-4711";
		File neu = WeltOrdner.mitKennung(pfad("S", "d"), WeltIdKennung.kennung(id));
		assertNotNull(neu);
		assertFalse(neu.getPath().contains(id));
		assertFalse(neu.getPath().contains("4711"));
	}

	// ---- Speicher ----

	@Test
	void speicherNimmtGueltigeIdUndVerwirftSie() {
		assertNull(WeltIdSpeicher.aktuell());
		assertTrue(WeltIdSpeicher.setzen("abcdefgh12345678"));
		assertEquals("abcdefgh12345678", WeltIdSpeicher.aktuell());
		WeltIdSpeicher.verwerfen();
		assertNull(WeltIdSpeicher.aktuell());
	}

	@Test
	void ungueltigeIdLoeschtDieVorherigeUndGiltAlsKeine() {
		assertTrue(WeltIdSpeicher.setzen("abcdefgh12345678"));
		assertFalse(WeltIdSpeicher.setzen("../kaputt"));
		assertNull(WeltIdSpeicher.aktuell());
		assertFalse(WeltIdSpeicher.setzen(null));
		assertNull(WeltIdSpeicher.aktuell());
	}

	// ---- Wahl: Tabelle aus der README ----

	@Test
	void wahlWeltIdHatVorrangVorSeed() {
		OrdnerWahl.Wahl w = OrdnerWahl.waehle("abcdefgh", 0xabL);
		assertEquals(new OrdnerWahl.Wahl("w-9c56cc51b374c3ba", OrdnerWahl.Art.WELT_ID), w);
	}

	@Test
	void wahlWeltIdAuchOhneSeed() {
		assertEquals(OrdnerWahl.Art.WELT_ID, OrdnerWahl.waehle("abcdefgh", null).art());
	}

	@Test
	void wahlOhneIdFaelltAufSeedZurueck() {
		assertEquals(new OrdnerWahl.Wahl("00000000000000ab", OrdnerWahl.Art.SEED), OrdnerWahl.waehle(null, 0xabL));
	}

	@Test
	void wahlUngueltigeIdFaelltAufSeedZurueck() {
		assertEquals(OrdnerWahl.Art.SEED, OrdnerWahl.waehle("../x", 1L).art());
		assertEquals(OrdnerWahl.Art.SEED, OrdnerWahl.waehle("kurz", 1L).art());
	}

	@Test
	void wahlOhneIdUndSeedGibtNull() {
		assertNull(OrdnerWahl.waehle(null, null));
		assertNull(OrdnerWahl.waehle("kaputt!", null));
	}

	@Test
	void gleicherSeedAndereIdAndererOrdner() {
		// der bisher ungeloeste Fall: zwei Welten mit gleichem Seed unter derselben Adresse
		long seed = 0x1234L;
		String a = OrdnerWahl.waehle("welt-a-0000001", seed).kennung();
		String b = OrdnerWahl.waehle("welt-b-0000002", seed).kennung();
		assertNotEquals(a, b);
		File basis = pfad("Server", "dim");
		assertNotEquals(WeltOrdner.mitKennung(basis, a), WeltOrdner.mitKennung(basis, b));
		assertNotEquals(WeltOrdner.mitKennung(basis, a), WeltOrdner.mitKennung(basis, seed), "ID-Ordner und Seed-Ordner sind getrennt");
	}

	// ---- Nachricht ----

	@Test
	void codecRundlauf() {
		FriendlyByteBuf buf = new FriendlyByteBuf(Unpooled.buffer());
		WeltIdEmpfaenger.CODEC.encode(buf, new WeltIdEmpfaenger.Nachricht("20261201T120000Z-ab12cd34"));
		assertEquals(new WeltIdEmpfaenger.Nachricht("20261201T120000Z-ab12cd34"), WeltIdEmpfaenger.CODEC.decode(buf));
		assertEquals(0, buf.readableBytes());
	}

	@Test
	void kennungDesKanals() {
		assertEquals("wanderwelt:weltid", WeltIdEmpfaenger.TYPE.id().toString());
	}

	@Test
	void formatEntsprichtDemServer() {
		// Vertrag mit chatverlauf (WeltIdTest.payloadFormatIstLaengenPraefixierterUtf8String): VarInt-Laenge, UTF-8-Bytes, sonst nichts.
		byte[] roh = new byte[] {8, 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'};
		FriendlyByteBuf buf = new FriendlyByteBuf(Unpooled.wrappedBuffer(roh));
		assertEquals("abcdefgh", WeltIdEmpfaenger.CODEC.decode(buf).id());
		FriendlyByteBuf aus = new FriendlyByteBuf(Unpooled.buffer());
		WeltIdEmpfaenger.CODEC.encode(aus, new WeltIdEmpfaenger.Nachricht("abcdefgh"));
		byte[] geschrieben = new byte[aus.readableBytes()];
		aus.readBytes(geschrieben);
		assertEquals(new String(roh, StandardCharsets.ISO_8859_1), new String(geschrieben, StandardCharsets.ISO_8859_1));
	}

	@Test
	void empfangenSpeichertNurGueltige() {
		WeltIdEmpfaenger.empfangen("abcdefgh12345678");
		assertEquals("abcdefgh12345678", WeltIdSpeicher.aktuell());
		WeltIdEmpfaenger.empfangen("zu kurz!");
		assertNull(WeltIdSpeicher.aktuell());
		WeltIdEmpfaenger.empfangen(null);
		assertNull(WeltIdSpeicher.aktuell());
	}
}
