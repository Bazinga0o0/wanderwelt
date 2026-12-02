package de.wanderwelt.lodsync;

import java.time.Duration;

/**
 * Zeitgrenzen, Wiederholung und Groessengrenzen der HTTP-Quelle. Im Betrieb gilt {@link #standard()};
 * Tests setzen kleine Werte.
 *
 * @param verbindung Zeit fuer den Verbindungsaufbau
 * @param antwortKopf Zeit bis die Antwortkopfzeilen da sind (der Dienst darf eine Region erst zusammensetzen)
 * @param leerlauf laengste Zeit, die ein einzelner Lesezugriff auf den Antwortstrom ohne Daten warten darf
 * @param maxVersuche Versuche je Anfrage (1 = keine Wiederholung)
 * @param backoffMs Wartezeit vor dem zweiten Versuch; verdoppelt sich je Versuch
 * @param maxWarteMs Obergrenze fuer jede Wartezeit (auch fuer {@code Retry-After})
 * @param maxSatz groesster erlaubter Datensatz einer Region (Bytes)
 * @param maxRegionBytes groesste erlaubte Antwort je Region (Bytes)
 * @param maxStandBytes groesste erlaubte Antwort von {@code /v1/lod/stand} (Bytes)
 * @param maxFehlerInFolge so viele Regionen in Folge mit Netz-/Dienstfehler beenden den Lauf
 * @param max429Versuche so viele Wiederholungen nach HTTP 429 (Dienst voll) gelten je Anfrage, zusaetzlich und getrennt
 *     von {@code maxVersuche}: der Dienst haelt je Antwort einen Platz, solange der Client liest (Minuten bei
 *     gedrosselter Einspeisung), da ist Warten sinnvoller als Aufgeben
 * @param maxPufferBytes so viele Nutzbytes darf eine Region im Speicher halten, bevor sie eingespeist wird (die Region wird
 *     erst ganz geladen, die Antwort geschlossen und dann in DHs Tempo eingespeist); darueber ist die Region fehlgeschlagen
 */
public record HttpEinstellungen(Duration verbindung, Duration antwortKopf, Duration leerlauf, int maxVersuche,
	long backoffMs, long maxWarteMs, int maxSatz, long maxRegionBytes, int maxStandBytes, int maxFehlerInFolge,
	int max429Versuche, long maxPufferBytes) {

	/** Standard fuer {@code maxPufferBytes}: Regionen liefern normal 5 bis 25 MB. */
	public static final long STANDARD_PUFFER = 64L * 1024 * 1024;

	/** Wie oben, mit der Standardgroesse des Puffers. */
	public HttpEinstellungen(Duration verbindung, Duration antwortKopf, Duration leerlauf, int maxVersuche,
		long backoffMs, long maxWarteMs, int maxSatz, long maxRegionBytes, int maxStandBytes, int maxFehlerInFolge,
		int max429Versuche) {
		this(verbindung, antwortKopf, leerlauf, maxVersuche, backoffMs, maxWarteMs, maxSatz, maxRegionBytes,
			maxStandBytes, maxFehlerInFolge, max429Versuche, STANDARD_PUFFER);
	}

	/** Wie oben, mit der Standardzahl von Wiederholungen nach 429. */
	public HttpEinstellungen(Duration verbindung, Duration antwortKopf, Duration leerlauf, int maxVersuche,
		long backoffMs, long maxWarteMs, int maxSatz, long maxRegionBytes, int maxStandBytes, int maxFehlerInFolge) {
		this(verbindung, antwortKopf, leerlauf, maxVersuche, backoffMs, maxWarteMs, maxSatz, maxRegionBytes,
			maxStandBytes, maxFehlerInFolge, 30, STANDARD_PUFFER);
	}

	public static HttpEinstellungen standard() {
		return new HttpEinstellungen(Duration.ofSeconds(10), Duration.ofSeconds(60), Duration.ofSeconds(30), 4,
			1000, 60_000, 2 * 1024 * 1024, 256L * 1024 * 1024, 8 * 1024 * 1024, 3, 30, STANDARD_PUFFER);
	}
}
