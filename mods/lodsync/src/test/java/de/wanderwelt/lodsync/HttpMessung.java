package de.wanderwelt.lodsync;

import java.net.URI;

/**
 * Misst den reinen HTTP-Durchsatz der {@link HttpQuelle} (Abruf, Parsen, Uebergabe ohne Umwandlung
 * und ohne Distant Horizons): {@code HttpMessung <url> <token> <dataVersion> [runden]}.
 */
public final class HttpMessung {
	private HttpMessung() {
	}

	public static void main(String[] args) throws Exception {
		URI url = URI.create(args[0]);
		String token = args[1];
		int dataVersion = Integer.parseInt(args[2]);
		int runden = args.length > 3 ? Integer.parseInt(args[3]) : 3;
		for (int r = 1; r <= runden; r++) {
			HttpQuelle q = new HttpQuelle(url, token, dataVersion, HttpEinstellungen.standard());
			long[] zaehler = new long[2];
			ChunkEmpfaenger leer = new ChunkEmpfaenger() {
				@Override
				public boolean weiter() {
					return true;
				}

				@Override
				public boolean interessiert(int chunkX, int chunkZ, long zeit) {
					return true;
				}

				@Override
				public Ergebnis annehmen(QuellChunk c) {
					zaehler[0]++;
					zaehler[1] += c.roh().daten().length;
					return Ergebnis.VERARBEITET;
				}
			};
			long t0 = System.nanoTime();
			AbgleichBericht b = q.abgleichen(new int[] {0, 0}, leer);
			double s = (System.nanoTime() - t0) / 1e9;
			System.out.printf("Runde %d: %d Chunks, %.1f MB Nutzdaten (%.1f MB Antwort) in %.2f s = %.0f Chunks/s, %.1f MB/s; %s%n",
				r, zaehler[0], zaehler[1] / 1e6, b.bytes / 1e6, s, zaehler[0] / s, b.bytes / 1e6 / s, b.zusammenfassung());
			q.schliessen();
		}
	}
}
