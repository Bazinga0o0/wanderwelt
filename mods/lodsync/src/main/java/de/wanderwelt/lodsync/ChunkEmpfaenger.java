package de.wanderwelt.lodsync;

/** Nimmt die Chunks einer {@link ChunkQuelle} entgegen (im Betrieb der {@code Einspeiser}). */
public interface ChunkEmpfaenger {
	/** Ausgang der Verarbeitung eines Chunks. */
	enum Ergebnis {
		/** Erledigt (eingereiht oder bewusst verworfen); der Chunk muss nicht erneut geholt werden. */
		VERARBEITET,
		/** Voruebergehend nicht moeglich (z. B. DH lehnt ab); die Region gilt nicht als abgeglichen. */
		FEHLER,
		/** Lauf beenden (Abbruch, Levelwechsel). */
		STOPP
	}

	/**
	 * Die Quelle meldet, dass ihr Stand nicht mehr der gleiche Verlauf ist (neue Welt, zurueckgeholter aelterer
	 * Stand): Zeitstempel der neuen Daten koennen kleiner sein als die schon eingespeisten. Der Empfaenger
	 * vergisst, was er eingespeist hat; was der Client live gesehen hat, bleibt. Wird vor den ersten Chunks des
	 * Abgleichs gerufen.
	 */
	default void neuerVerlauf() {
	}

	/** Soll der Lauf weitergehen? Falsch bei Abbruch oder erreichter Hoechstzahl. */
	boolean weiter();

	/**
	 * Vorrangregel: lohnt es sich, diesen Chunk zu holen bzw. einzuspeisen? Falsch heisst: der Chunk ist erledigt.
	 * Wird beim Laden (um Bytes zu sparen, ggf. von einem anderen Faden) und noch einmal unmittelbar vor
	 * {@link #annehmen} gefragt (der Chunk kann waehrend der Wartezeit live gesehen worden sein); muss daher
	 * nebenlaeufig benutzbar sein.
	 */
	boolean interessiert(int chunkX, int chunkZ, long zeit);

	/**
	 * Wie viele Chunks nimmt der Lauf noch hoechstens an (Rest der Hoechstzahl)? Die Quelle laedt die naechste Region
	 * nur vor, wenn dieser Rest ueber dem liegt, was die aktuelle Region noch liefert; sonst waere das Vorladen
	 * verschwendet. Standard: unbegrenzt.
	 */
	default int platz() {
		return Integer.MAX_VALUE;
	}

	Ergebnis annehmen(QuellChunk chunk) throws InterruptedException;
}
