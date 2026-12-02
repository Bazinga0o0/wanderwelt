package de.wanderwelt.lodsync;

import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.nio.channels.FileChannel;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardOpenOption;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Nur lesender Zugriff auf eine Region-Datei (.mca), ohne Minecraft-Klassen (testbar).
 *
 * <p>Format: 4096 Byte Offsets (je Chunk 4 Byte: Sektor*256 + Sektoranzahl), 4096 Byte Zeitstempel
 * (Sekunden, 4 Byte), dann Chunkdaten in 4096-Byte-Sektoren: 4 Byte Laenge (inkl. Versionsbyte),
 * 1 Byte Kompressionsversion (Bit 0x80 = Daten liegen extern in {@code c.X.Z.mcc}), dann die Daten.
 * Entpackt wird nicht hier, sondern mit Minecrafts {@code RegionFileVersion}.
 */
public final class RegionDatei {
	private static final Pattern NAME = Pattern.compile("r\\.(-?\\d+)\\.(-?\\d+)\\.mca");
	private static final int SEKTOR = 4096;

	/** Rohdaten eines Chunks: Kompressionsversion und noch komprimierte Bytes. */
	public record Roh(int version, byte[] daten) {
	}

	public final Path pfad;
	public final int regionX;
	public final int regionZ;
	/** Je Chunk (Index lokalX + lokalZ*32): Sektorangabe, 0 = nicht vorhanden. */
	public final int[] offsets = new int[1024];
	/** Je Chunk: Zeitstempel in Sekunden. */
	public final int[] zeiten = new int[1024];

	private RegionDatei(Path pfad, int regionX, int regionZ) {
		this.pfad = pfad;
		this.regionX = regionX;
		this.regionZ = regionZ;
	}

	/** Liefert {regionX, regionZ} aus dem Dateinamen {@code r.X.Z.mca} oder null. */
	public static int[] regionAusName(String dateiname) {
		Matcher m = NAME.matcher(dateiname);
		if (!m.matches()) {
			return null;
		}
		try {
			return new int[] {Integer.parseInt(m.group(1)), Integer.parseInt(m.group(2))};
		} catch (NumberFormatException e) {
			return null;
		}
	}

	public static int index(int lokalX, int lokalZ) {
		return lokalX + lokalZ * 32;
	}

	/** Liest den Kopf. Wirft IOException bei Lesefehlern, IllegalArgumentException bei falschem Namen. */
	public static RegionDatei kopfLesen(Path mca) throws IOException {
		int[] r = regionAusName(mca.getFileName().toString());
		if (r == null) {
			throw new IllegalArgumentException("kein Regionsdateiname: " + mca.getFileName());
		}
		RegionDatei d = new RegionDatei(mca, r[0], r[1]);
		ByteBuffer kopf = ByteBuffer.allocate(2 * SEKTOR).order(ByteOrder.BIG_ENDIAN);
		try (FileChannel ch = FileChannel.open(mca, StandardOpenOption.READ)) {
			while (kopf.hasRemaining()) {
				if (ch.read(kopf, kopf.position()) < 0) {
					break;
				}
			}
		}
		// abgeschnittener Kopf: die fehlenden Teile bleiben 0 = nicht vorhanden
		for (int i = 0; i < 1024; i++) {
			d.offsets[i] = kopf.getInt(i * 4);
			d.zeiten[i] = kopf.getInt(SEKTOR + i * 4);
		}
		return d;
	}

	public boolean vorhanden(int lokalX, int lokalZ) {
		int i = index(lokalX, lokalZ);
		return offsets[i] != 0 && zeiten[i] != 0;
	}

	public int zeit(int lokalX, int lokalZ) {
		return zeiten[index(lokalX, lokalZ)];
	}

	/**
	 * Liest die Rohdaten eines Chunks. Null, wenn der Eintrag fehlt oder ungueltig ist
	 * (ausserhalb der Datei, Laenge unplausibel, externe Datei fehlt).
	 */
	public Roh chunkLesen(int lokalX, int lokalZ) throws IOException {
		int off = offsets[index(lokalX, lokalZ)];
		if (off == 0) {
			return null;
		}
		long sektor = (off >>> 8) & 0xFFFFFFL;
		int anzahl = off & 0xFF;
		if (sektor < 2 || anzahl == 0) {
			return null;
		}
		ByteBuffer kopf = ByteBuffer.allocate(5).order(ByteOrder.BIG_ENDIAN);
		long pos = sektor * SEKTOR;
		try (FileChannel ch = FileChannel.open(pfad, StandardOpenOption.READ)) {
			long groesse = ch.size();
			if (pos + 5 > groesse) {
				return null;
			}
			readFully(ch, kopf, pos);
			kopf.flip();
			int laenge = kopf.getInt();
			int version = kopf.get() & 0xFF;
			if (laenge <= 0) {
				return null;
			}
			int nutz = laenge - 1;
			boolean extern = (version & 0x80) != 0;
			int v = version & 0x7F;
			if (extern) {
				Path mcc = pfad.resolveSibling("c." + (regionX * 32 + lokalX) + "." + (regionZ * 32 + lokalZ) + ".mcc");
				if (!Files.isRegularFile(mcc)) {
					return null;
				}
				return new Roh(v, Files.readAllBytes(mcc));
			}
			if (nutz < 0 || nutz > (long) anzahl * SEKTOR || pos + 5 + nutz > groesse) {
				return null;
			}
			ByteBuffer daten = ByteBuffer.allocate(nutz);
			readFully(ch, daten, pos + 5);
			return new Roh(v, daten.array());
		}
	}

	private static void readFully(FileChannel ch, ByteBuffer b, long pos) throws IOException {
		long p = pos;
		while (b.hasRemaining()) {
			int n = ch.read(b, p);
			if (n < 0) {
				throw new IOException("Datei zu kurz");
			}
			p += n;
		}
	}
}
