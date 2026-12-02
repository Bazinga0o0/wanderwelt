package de.wanderwelt.lodsync;

/**
 * Woher die fernen Chunks kommen: lokaler Ordner mit Region-Dateien ({@link OrdnerQuelle}) oder
 * HTTP-Dienst des Koordinators ({@link HttpQuelle}). Eine Quelle liefert bei jedem Abgleich nur
 * das, was sie fuer neu oder geaendert haelt; ob ein Chunk eingespeist wird, entscheidet der
 * {@link ChunkEmpfaenger} (Vorrangregel).
 */
public interface ChunkQuelle {
	/** Kurzbeschreibung fuer das Log (ohne Geheimnisse). */
	String beschreibung();

	/**
	 * Ein Abgleich. Fehler der Quelle (Netz, Auth, Datenversion ...) werden im Bericht gemeldet,
	 * nicht geworfen.
	 *
	 * @param mitte {chunkX, chunkZ} der Spielerposition (naechste zuerst)
	 */
	AbgleichBericht abgleichen(int[] mitte, ChunkEmpfaenger empfaenger) throws InterruptedException;

	/** Vergisst den Merkstand (z. B. bei einem neuen Beitritt oder fuer einen Lauf, der alles neu holen soll). */
	default void zuruecksetzen() {
	}
}
