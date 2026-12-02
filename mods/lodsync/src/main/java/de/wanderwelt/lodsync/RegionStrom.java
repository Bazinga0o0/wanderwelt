package de.wanderwelt.lodsync;

import java.io.DataInputStream;
import java.io.EOFException;
import java.io.IOException;
import java.io.InputStream;
import java.util.BitSet;

/**
 * Streamender Parser fuer die Antwort von {@code GET /v1/lod/region/{x}/{z}}: Datensaetze
 * {@code int32 chunkX, int32 chunkZ, int32 zeitstempel, int32 laenge, uint8 kompression,
 * byte[laenge-1] daten} (Big Endian, {@code laenge} zaehlt Kompressionsbyte plus Daten).
 * Es wird nie mehr als ein Datensatz gleichzeitig gehalten. Reines Java, ohne Minecraft.
 *
 * <p>Gegen boesartige oder kaputte Antworten: Laenge wird vor jeder Allokation geprueft
 * ({@code 1 ... maxSatz}), Koordinaten muessen in der angefragten Region liegen, kein Chunk darf
 * doppelt vorkommen, die Kompressionsart muss bekannt sein, die Gesamtmenge ist begrenzt.
 * Bei Unsinn wird {@link ProtokollFehler} geworfen (nicht wiederholen); bei abgeschnittenem
 * Strom eine gewoehnliche {@link IOException} (kann ein Netzfehler sein, Wiederholung sinnvoll).
 */
public final class RegionStrom {
	/** Unsinn in der Antwort des Dienstes. Eine Wiederholung hilft nicht. */
	public static final class ProtokollFehler extends IOException {
		private static final long serialVersionUID = 1L;

		public ProtokollFehler(String message) {
			super(message);
		}
	}

	/** Empfaenger der Datensaetze. */
	public interface Handler {
		/** Soll der Datensatz gelesen werden? Falsch: Bytes werden uebersprungen (nichts allokiert). */
		boolean wollen(int chunkX, int chunkZ, long zeit);

		/** Ein gelesener Datensatz. Falsch beendet das Lesen vorzeitig. */
		boolean satz(QuellChunk chunk) throws InterruptedException;

		/** Vor jedem Datensatz gefragt; falsch beendet das Lesen vorzeitig. */
		boolean weiter();
	}

	/** Zaehler eines Durchlaufs. */
	public static final class Ergebnis {
		/** Datensaetze, deren Kopf gelesen wurde (nach den Pruefungen, inklusive uebersprungener). */
		public int gesehen;
		/** An {@link Handler#satz} uebergeben. */
		public int uebergeben;
		/** Wegen {@code zeit <= since} oder {@code wollen == false} uebersprungen. */
		public int uebersprungen;
		/** Hoechster Zeitstempel (Sekunden, vorzeichenlos) aller gesehenen Datensaetze, -1 wenn keiner. */
		public long maxZeit = -1;
		/** Nutzbytes (alles ab dem ersten Datensatzkopf). */
		public long bytes;
		/** Der Handler hat vorzeitig beendet; die Region ist dann nicht vollstaendig gelesen. */
		public boolean vorzeitig;
	}

	public static final int KOPF = 16;

	private RegionStrom() {
	}

	/** Erlaubte Kompressionsarten im .mca-Format: 1 gzip, 2 deflate, 3 keine, 4 lz4. */
	static boolean kompressionBekannt(int k) {
		return k >= 1 && k <= 4;
	}

	/**
	 * Liest den Strom bis zum Ende oder bis der Handler abbricht.
	 *
	 * @param regionX Region, die angefragt wurde
	 * @param regionZ Region, die angefragt wurde
	 * @param since Datensaetze mit {@code zeit <= since} werden ohne Handler-Aufruf uebersprungen
	 * @param maxSatz groesste erlaubte {@code laenge} eines Datensatzes (Bytes)
	 * @param maxGesamt groesste erlaubte Gesamtmenge je Region (Bytes)
	 */
	public static Ergebnis lesen(InputStream roh, int regionX, int regionZ, long since, int maxSatz, long maxGesamt,
		Handler handler) throws IOException, InterruptedException {
		DataInputStream in = new DataInputStream(roh);
		Ergebnis erg = new Ergebnis();
		BitSet gesehen = new BitSet(1024);
		byte[] kopf = new byte[KOPF];
		while (true) {
			if (!handler.weiter()) {
				erg.vorzeitig = true;
				return erg;
			}
			int n = in.readNBytes(kopf, 0, 1);
			if (n == 0) {
				return erg; // sauberes Ende an einer Satzgrenze
			}
			try {
				in.readFully(kopf, 1, KOPF - 1);
			} catch (EOFException e) {
				throw new IOException("Strom im Satzkopf abgeschnitten (nach " + erg.gesehen + " Saetzen)");
			}
			int chunkX = i32(kopf, 0);
			int chunkZ = i32(kopf, 4);
			long zeit = i32(kopf, 8) & 0xFFFFFFFFL;
			int laenge = i32(kopf, 12);
			if (laenge < 1 || laenge > maxSatz) {
				throw new ProtokollFehler("unplausible Satzlaenge " + laenge + " (erlaubt 1 bis " + maxSatz + ")");
			}
			if (Math.floorDiv(chunkX, 32) != regionX || Math.floorDiv(chunkZ, 32) != regionZ) {
				throw new ProtokollFehler("Chunk " + chunkX + "," + chunkZ + " liegt nicht in Region " + regionX + "," + regionZ);
			}
			int lokal = (chunkX & 31) + (chunkZ & 31) * 32;
			if (gesehen.get(lokal)) {
				throw new ProtokollFehler("Chunk " + chunkX + "," + chunkZ + " doppelt in einer Antwort");
			}
			gesehen.set(lokal);
			erg.bytes += KOPF + (long) laenge;
			if (erg.bytes > maxGesamt) {
				throw new ProtokollFehler("Antwort ueberschreitet " + maxGesamt + " Bytes");
			}
			int komp;
			try {
				komp = in.readUnsignedByte();
			} catch (EOFException e) {
				throw new IOException("Strom vor dem Kompressionsbyte abgeschnitten");
			}
			if (!kompressionBekannt(komp)) {
				throw new ProtokollFehler("unbekannte Kompressionsart " + komp);
			}
			erg.gesehen++;
			erg.maxZeit = Math.max(erg.maxZeit, zeit);
			int nutz = laenge - 1;
			if (zeit <= since || !handler.wollen(chunkX, chunkZ, zeit)) {
				erg.uebersprungen++;
				try {
					in.skipNBytes(nutz);
				} catch (EOFException e) {
					throw new IOException("Strom im Satz abgeschnitten (uebersprungen)");
				}
				continue;
			}
			byte[] daten = new byte[nutz];
			try {
				in.readFully(daten);
			} catch (EOFException e) {
				throw new IOException("Strom im Satz abgeschnitten (nach " + erg.gesehen + " Saetzen)");
			}
			erg.uebergeben++;
			if (!handler.satz(new QuellChunk(chunkX, chunkZ, zeit, new RegionDatei.Roh(komp, daten)))) {
				erg.vorzeitig = true;
				return erg;
			}
		}
	}

	private static int i32(byte[] b, int o) {
		return ((b[o] & 0xFF) << 24) | ((b[o + 1] & 0xFF) << 16) | ((b[o + 2] & 0xFF) << 8) | (b[o + 3] & 0xFF);
	}
}
