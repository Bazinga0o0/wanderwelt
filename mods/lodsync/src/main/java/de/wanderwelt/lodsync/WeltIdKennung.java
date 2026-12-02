package de.wanderwelt.lodsync;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;

/**
 * Die Wanderwelt-Welt-ID (vom Server in der Konfigurationsphase geschickt, siehe {@link WeltIdEmpfaenger}) und
 * die Ordner-Kennung, die daraus wird. Rein, ohne Minecraft- oder DH-Klassen.
 *
 * <p>Die rohe ID kommt von aussen und wird nie in einen Pfad geschrieben: Sie wird zuerst auf das Format
 * geprueft (8 bis 64 Zeichen aus {@code A-Z a-z 0-9 - _}) und dann zu {@code w-<16 Hex>} gehasht (SHA-256, die ersten
 * 8 Bytes). Der Praefix {@code w-} trennt diese Ordner von den Seed-Ordnern ({@code <16 Hex>} ohne Praefix).
 */
final class WeltIdKennung {
	static final int MIN = 8;
	static final int MAX = 64;
	/** Praefix der Ordner-Kennung einer Welt-ID. */
	static final String PRAEFIX = "w-";

	private WeltIdKennung() {
	}

	/** Hat {@code id} das erlaubte Format (8 bis 64 Zeichen aus A-Z a-z 0-9 - _)? */
	static boolean gueltig(String id) {
		if (id == null || id.length() < MIN || id.length() > MAX) {
			return false;
		}
		for (int i = 0; i < id.length(); i++) {
			char c = id.charAt(i);
			boolean ok = (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-' || c == '_';
			if (!ok) {
				return false;
			}
		}
		return true;
	}

	/** Ordner-Kennung {@code w-<16 Hex, klein>} zu einer gueltigen ID, sonst {@code null}. */
	static String kennung(String id) {
		if (!gueltig(id)) {
			return null;
		}
		byte[] hash;
		try {
			hash = MessageDigest.getInstance("SHA-256").digest(id.getBytes(StandardCharsets.UTF_8));
		} catch (NoSuchAlgorithmException e) {
			throw new IllegalStateException("SHA-256 fehlt", e); // jede Java-Laufzeit hat SHA-256
		}
		StringBuilder sb = new StringBuilder(PRAEFIX);
		for (int i = 0; i < 8; i++) {
			sb.append(Character.forDigit((hash[i] >> 4) & 0xF, 16)).append(Character.forDigit(hash[i] & 0xF, 16));
		}
		return sb.toString();
	}

	/** Gekuerzte Form fuer das Log (Praefix plus 6 Stellen). */
	static String kurz(String kennung) {
		return kennung.length() > PRAEFIX.length() + 6 ? kennung.substring(0, PRAEFIX.length() + 6) + "..." : kennung;
	}

	/** Ist {@code kennung} eine von {@link #kennung} oder {@link WeltOrdner#kennung} erzeugte, pfadsichere Kennung? */
	static boolean pfadsicher(String kennung) {
		if (kennung == null) {
			return false;
		}
		String hex = kennung.startsWith(PRAEFIX) ? kennung.substring(PRAEFIX.length()) : kennung;
		if (hex.length() != 16) {
			return false;
		}
		for (int i = 0; i < hex.length(); i++) {
			char c = hex.charAt(i);
			if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'))) {
				return false;
			}
		}
		return true;
	}
}
