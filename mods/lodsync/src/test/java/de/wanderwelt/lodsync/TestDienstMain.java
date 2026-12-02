package de.wanderwelt.lodsync;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import net.minecraft.nbt.NbtUtils;

/**
 * Startet den {@link TestDienst} von Hand (Gradle-Aufgabe {@code testDienst}). Beendet sich, wenn auf
 * der Standardeingabe das Ende kommt oder eine Zeile "stop" gelesen wird. Ohne {@code --data-version}
 * wird die Datenversion aus dem ersten gueltigen Chunk des Ordners gelesen.
 */
public final class TestDienstMain {
	private TestDienstMain() {
	}

	public static void main(String[] args) throws Exception {
		Path ordner = null;
		int port = 8765;
		String token = "test-token";
		Integer dataVersion = null;
		for (int i = 0; i + 1 < args.length; i += 2) {
			switch (args[i]) {
				case "--ordner" -> ordner = Path.of(args[i + 1]);
				case "--port" -> port = Integer.parseInt(args[i + 1]);
				case "--token" -> token = args[i + 1];
				case "--data-version" -> dataVersion = Integer.parseInt(args[i + 1]);
				default -> throw new IllegalArgumentException("unbekannt: " + args[i]);
			}
		}
		if (ordner == null) {
			throw new IllegalArgumentException("--ordner fehlt");
		}
		Path regionen = QuellIndex.regionOrdner(ordner);
		if (regionen == null) {
			throw new IOException("keine Region-Dateien in " + ordner);
		}
		int dv = dataVersion != null ? dataVersion : dataVersionLesen(regionen);
		try (TestDienst d = new TestDienst(regionen, token, dv, port).start()) {
			System.out.println("TESTDIENST bereit: " + d.url() + " ordner=" + regionen + " data_version=" + dv);
			System.out.flush();
			java.io.BufferedReader in = new java.io.BufferedReader(new java.io.InputStreamReader(System.in));
			String zeile;
			while ((zeile = in.readLine()) != null) {
				if (zeile.trim().equals("stop")) {
					break;
				}
			}
			if (zeile == null) {
				Thread.sleep(Long.MAX_VALUE); // keine Standardeingabe (Hintergrundlauf): weiterlaufen bis zum Abbruch
			}
		}
	}

	private static int dataVersionLesen(Path regionen) throws IOException {
		QuellIndex idx = QuellIndex.lesen(regionen, null);
		for (QuellIndex.Eintrag e : idx.eintraege) {
			RegionDatei.Roh roh = e.region().chunkLesen(e.lokalX(), e.lokalZ());
			if (roh != null) {
				return NbtUtils.getDataVersion(ChunkUmwandler.nbtLesen(roh));
			}
		}
		throw new IOException("kein lesbarer Chunk zum Ermitteln der Datenversion");
	}
}
