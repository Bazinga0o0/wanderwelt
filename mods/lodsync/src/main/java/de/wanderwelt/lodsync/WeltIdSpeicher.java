package de.wanderwelt.lodsync;

/**
 * Haelt die Welt-ID der aktuellen Verbindung, nur im Speicher. Gesetzt vom {@link WeltIdEmpfaenger} in der
 * Konfigurationsphase, verworfen beim Start der naechsten Konfiguration und beim Trennen. Nie auf der Platte.
 * Eine ungueltige ID zaehlt als "keine ID" und loescht auch eine zuvor gespeicherte (es gilt immer die letzte Nachricht).
 */
final class WeltIdSpeicher {
	private static volatile String id;

	private WeltIdSpeicher() {
	}

	/** Uebernimmt {@code roh}, wenn es eine gueltige ID ist. Gibt zurueck, ob eine ID gespeichert ist. */
	static boolean setzen(String roh) {
		if (WeltIdKennung.gueltig(roh)) {
			id = roh;
			return true;
		}
		id = null;
		return false;
	}

	static void verwerfen() {
		id = null;
	}

	/** Die ID der aktuellen Verbindung oder {@code null}. */
	static String aktuell() {
		return id;
	}
}
