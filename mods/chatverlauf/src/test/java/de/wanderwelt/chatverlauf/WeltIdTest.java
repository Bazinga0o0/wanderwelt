package de.wanderwelt.chatverlauf;

import io.netty.buffer.Unpooled;
import net.minecraft.network.FriendlyByteBuf;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class WeltIdTest {
	@TempDir
	Path welt;

	private void schreibe(byte[] inhalt) throws IOException {
		Files.write(welt.resolve(WeltId.DATEI), inhalt);
	}

	private void schreibe(String inhalt) throws IOException {
		schreibe(inhalt.getBytes(StandardCharsets.UTF_8));
	}

	@Test
	void gueltigeFormen() {
		for (String ok : List.of("20261201T120000Z-ab12cd34", "0123456789abcdef0123456789abcdef", "ABCDEFGH", "a_b-c_d-e",
				"x".repeat(64))) {
			assertTrue(WeltId.gueltig(ok), ok);
		}
	}

	@Test
	void ungueltigeFormen() {
		for (String falsch : List.of("", "abcdefg", "x".repeat(65), "abcd efgh", "abcdefgh\n", "../abcdefg", "ab/cdefgh",
				"ab\\cdefgh", "abcdefg.", "abcdefgä", "abcdefg\u0000", "abcdefg:1", "abcdefg​")) {
			assertFalse(WeltId.gueltig(falsch), "'" + falsch.replace("\u0000", "\\0") + "'");
		}
		assertFalse(WeltId.gueltig(null));
	}

	@Test
	void fehlendeDateiIstKeineIdUndKeinHinweis() {
		WeltId.Lesung l = WeltId.lesen(welt);
		assertNull(l.id());
		assertNull(l.hinweis());
		assertFalse(Files.exists(welt.resolve(WeltId.DATEI)), "die Mod legt nie eine Datei an");
	}

	@Test
	void fehlenderOrdnerIstKeineIdUndKeinFehler() {
		WeltId.Lesung l = WeltId.lesen(welt.resolve("gibtsnicht"));
		assertNull(l.id());
		assertNull(l.hinweis());
	}

	@Test
	void liestMitUndOhneZeilenumbruchUndLaesstDieDateiUnberuehrt() throws IOException {
		for (String inhalt : List.of("abcdefgh12345678", "abcdefgh12345678\n", "abcdefgh12345678\r\n", "abcdefgh12345678 \n\n")) {
			schreibe(inhalt);
			assertEquals("abcdefgh12345678", WeltId.lesen(welt).id(), inhalt);
			assertArrayEquals(inhalt.getBytes(StandardCharsets.UTF_8), Files.readAllBytes(welt.resolve(WeltId.DATEI)));
		}
	}

	@Test
	void bomAmAnfangWirdToleriert() throws IOException {
		schreibe("﻿abcdefgh12345678\n");
		assertEquals("abcdefgh12345678", WeltId.lesen(welt).id());
	}

	@Test
	void fuehrenderLeerraumIstKeineGueltigeId() throws IOException {
		schreibe(" abcdefgh12345678\n");
		WeltId.Lesung l = WeltId.lesen(welt);
		assertNull(l.id());
		assertNotNull(l.hinweis());
	}

	@Test
	void unbrauchbareInhalteGebenKeineIdUndEinenHinweis() throws IOException {
		for (String inhalt : List.of("", "\n", "kurz", "mit leerzeichen drin", "../../etc/passwd", "abcdefgh\nzweite-zeile",
				"x".repeat(65), "ümlaut-ümlaut-ümlaut")) {
			schreibe(inhalt);
			WeltId.Lesung l = WeltId.lesen(welt);
			assertNull(l.id(), inhalt);
			assertNotNull(l.hinweis(), inhalt);
		}
	}

	@Test
	void dateigrenze() throws IOException {
		schreibe("a".repeat(WeltId.MAX_DATEI + 1));
		assertNull(WeltId.lesen(welt).id());
		schreibe("a".repeat(WeltId.MAX_DATEI)); // an der Dateigrenze, aber laenger als MAX: ungueltig
		assertNull(WeltId.lesen(welt).id());
		// 64 Zeichen plus Zeilenumbrueche bis genau zur Dateigrenze bleibt gueltig, ein Byte mehr nicht
		schreibe("a".repeat(64) + "\n".repeat(WeltId.MAX_DATEI - 64));
		assertEquals("a".repeat(64), WeltId.lesen(welt).id());
		schreibe("a".repeat(64) + "\n".repeat(WeltId.MAX_DATEI - 63));
		assertNull(WeltId.lesen(welt).id());
	}

	@Test
	void ungueltigesUtf8WirdAbgelehnt() throws IOException {
		schreibe(new byte[] {'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', (byte) 0xC3});
		assertNull(WeltId.lesen(welt).id());
		schreibe(new byte[] {'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 0});
		assertNull(WeltId.lesen(welt).id());
	}

	@Test
	void einOrdnerAnStelleDerDateiIstKeineIdUndKeinAbsturz() throws IOException {
		Files.createDirectory(welt.resolve(WeltId.DATEI));
		WeltId.Lesung l = WeltId.lesen(welt);
		assertNull(l.id());
		assertNotNull(l.hinweis());
	}

	@Test
	void payloadCodecRundlauf() {
		FriendlyByteBuf buf = new FriendlyByteBuf(Unpooled.buffer());
		WeltIdPayload.CODEC.encode(buf, new WeltIdPayload("20261201T120000Z-ab12cd34"));
		assertEquals(new WeltIdPayload("20261201T120000Z-ab12cd34"), WeltIdPayload.CODEC.decode(buf));
		assertEquals(0, buf.readableBytes(), "die Nachricht besteht nur aus dem String");
	}

	@Test
	void payloadHatDieKennungWanderweltWeltid() {
		assertEquals("wanderwelt:weltid", WeltIdPayload.TYPE.id().toString());
		assertEquals("wanderwelt:weltid", new WeltIdPayload("abcdefgh").type().id().toString());
	}

	@Test
	void payloadFormatIstLaengenPraefixierterUtf8String() {
		// Vertrag mit der Client-Mod (lodsync): VarInt-Laenge, dann UTF-8-Bytes, sonst nichts.
		FriendlyByteBuf buf = new FriendlyByteBuf(Unpooled.buffer());
		WeltIdPayload.CODEC.encode(buf, new WeltIdPayload("abcdefgh"));
		byte[] roh = new byte[buf.readableBytes()];
		buf.readBytes(roh);
		assertEquals(9, roh.length);
		assertEquals(8, roh[0]);
		assertEquals("abcdefgh", new String(roh, 1, 8, StandardCharsets.US_ASCII));
	}

	@Test
	void zuLangerStringWirdBeimSendenAbgelehnt() {
		FriendlyByteBuf buf = new FriendlyByteBuf(Unpooled.buffer());
		assertThrows(RuntimeException.class,
				() -> WeltIdPayload.CODEC.encode(buf, new WeltIdPayload("a".repeat(WeltIdPayload.LESE_GRENZE + 1))));
	}
}
