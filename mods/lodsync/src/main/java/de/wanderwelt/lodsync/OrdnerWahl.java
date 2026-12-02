package de.wanderwelt.lodsync;

/**
 * Entscheidet, welche Kennung der DH-Ordner einer Welt bekommt (rein, ohne Minecraft/DH). Voraussetzung ist, dass
 * der Hook ueberhaupt gilt (Konfiguration {@code ordner_je_welt=true}, Adresse passt, Mehrspieler-Level); sonst
 * bleibt der DH-Standard und diese Klasse wird nicht gefragt.
 *
 * <ol>
 *   <li>Welt-ID vom Wanderwelt-Server vorhanden und gueltig: {@code w-<16 Hex>} (gehashte ID).
 *   <li>sonst Seed-Hash der Welt lesbar: {@code <16 Hex>} (wie vor der Welt-ID).
 *   <li>sonst nichts: DH-Standard.
 * </ol>
 */
final class OrdnerWahl {
	enum Art { WELT_ID, SEED }

	/** Die gewaehlte Kennung (pfadsicher) und woher sie stammt. */
	record Wahl(String kennung, Art art) {
	}

	private OrdnerWahl() {
	}

	/**
	 * @param weltId   die empfangene Welt-ID oder {@code null}
	 * @param seedHash der Seed-Hash der Welt oder {@code null} (wird nur gebraucht, wenn keine gueltige Welt-ID da ist)
	 * @return die Wahl oder {@code null} (DH-Standard)
	 */
	static Wahl waehle(String weltId, Long seedHash) {
		String k = WeltIdKennung.kennung(weltId);
		if (k != null) {
			return new Wahl(k, Art.WELT_ID);
		}
		if (seedHash != null) {
			return new Wahl(WeltOrdner.kennung(seedHash), Art.SEED);
		}
		return null;
	}
}
