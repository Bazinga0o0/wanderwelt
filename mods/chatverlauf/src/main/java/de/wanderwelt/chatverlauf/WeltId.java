package de.wanderwelt.chatverlauf;

import java.io.IOException;
import java.io.InputStream;
import java.nio.ByteBuffer;
import java.nio.charset.CharacterCodingException;
import java.nio.charset.CodingErrorAction;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.LinkOption;
import java.nio.file.Path;

/**
 * Die Wanderwelt-Welt-ID: eine eindeutige Kennung der Welt, die als Datei {@value #DATEI} im
 * Weltordner liegt und damit mit jedem Stand zum nächsten Host wandert. Der wanderwelt-Starter
 * schreibt sie (einmal, nie überschrieben); diese Mod liest sie nur und legt sie nie an.
 *
 * <p>Format: 8 bis 64 Zeichen aus {@code A-Z a-z 0-9 - _} (der Zeichensatz der Weltkennungen des
 * Koordinators, ohne Pfad- oder Steuerzeichen). Die Datei enthält die ID und optional einen
 * Zeilenumbruch. Alles andere (zu groß, falsches Zeichen, leer) gilt als "keine ID".
 */
final class WeltId {
	static final String DATEI = "wanderwelt-weltid.txt";
	static final int MIN = 8;
	static final int MAX = 64;
	/** So viele Bytes der Datei werden höchstens gelesen; mehr ist keine ID. */
	static final int MAX_DATEI = 256;

	private WeltId() {
	}

	/** Ergebnis von {@link #lesen}: {@code id} ist null, wenn es keine gültige ID gibt; {@code hinweis} nur bei einer vorhandenen, aber unbrauchbaren Datei. */
	record Lesung(String id, String hinweis) {
	}

	static boolean gueltig(String s) {
		if (s == null || s.length() < MIN || s.length() > MAX) {
			return false;
		}
		for (int i = 0; i < s.length(); i++) {
			char c = s.charAt(i);
			boolean ok = (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-' || c == '_';
			if (!ok) {
				return false;
			}
		}
		return true;
	}

	/**
	 * Liest die ID aus {@code <weltOrdner>/wanderwelt-weltid.txt}. Fehlt die Datei: keine ID, kein Hinweis.
	 * Nur normale Dateien (kein Ordner, kein Link) und höchstens {@value #MAX_DATEI} Bytes. Schreibt nie.
	 */
	static Lesung lesen(Path weltOrdner) {
		Path datei = weltOrdner.resolve(DATEI);
		if (!Files.exists(datei, LinkOption.NOFOLLOW_LINKS)) {
			return new Lesung(null, null);
		}
		if (!Files.isRegularFile(datei, LinkOption.NOFOLLOW_LINKS)) {
			return new Lesung(null, DATEI + " ist keine normale Datei");
		}
		byte[] roh;
		try (InputStream in = Files.newInputStream(datei)) {
			roh = in.readNBytes(MAX_DATEI + 1);
		} catch (IOException e) {
			return new Lesung(null, DATEI + " nicht lesbar: " + e);
		}
		if (roh.length > MAX_DATEI) {
			return new Lesung(null, DATEI + " ist zu groß");
		}
		String text;
		try {
			text = StandardCharsets.UTF_8.newDecoder()
					.onMalformedInput(CodingErrorAction.REPORT)
					.onUnmappableCharacter(CodingErrorAction.REPORT)
					.decode(ByteBuffer.wrap(roh)).toString();
		} catch (CharacterCodingException e) {
			return new Lesung(null, DATEI + " ist kein UTF-8-Text");
		}
		// Ein abschließender Zeilenumbruch (auch mit BOM davor) gehört nicht zur ID.
		if (text.startsWith("﻿")) {
			text = text.substring(1);
		}
		String id = text.stripTrailing();
		if (!gueltig(id)) {
			return new Lesung(null, DATEI + " enthält keine gültige ID (" + MIN + " bis " + MAX + " Zeichen aus A-Z a-z 0-9 - _)");
		}
		return new Lesung(id, null);
	}
}
