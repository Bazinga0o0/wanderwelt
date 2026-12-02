package de.wanderwelt.lodsync;

import java.net.URI;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.atomic.AtomicLong;

/**
 * Lasttest ohne Minecraft und DH: mehrere {@link HttpQuelle}-Clients (je ein Token/Konto) holen gleichzeitig
 * den ganzen Stand vom Dienst:
 * {@code HttpLast <url> <dataVersion> <token1,token2,...> [runden] [parallel-je-konto] [drossel-ms-je-chunk]}.
 * Die Drossel bildet die Einspeisung der echten Mod nach (12 ms je Chunk), die den Strom langsam liest.
 * Jede Runde beginnt mit frischen Clients (leerer Merkstand), also mit vollem Abruf; ab der zweiten Runde
 * kommen die Regionen im Dienst aus dem Cache. Gemeldet werden je Client Dauer, Chunks, Bytes, Wiederholungen
 * (429) und die Meldungen.
 */
public final class HttpLast {
	private HttpLast() {
	}

	public static void main(String[] args) throws Exception {
		URI url = URI.create(args[0]);
		int dataVersion = Integer.parseInt(args[1]);
		String[] tokens = args[2].split(",");
		int runden = args.length > 3 ? Integer.parseInt(args[3]) : 2;
		int jeKonto = args.length > 4 ? Integer.parseInt(args[4]) : 1;
		long drossel = args.length > 5 ? Long.parseLong(args[5]) : 0;
		for (int runde = 1; runde <= runden; runde++) {
			int n = tokens.length * jeKonto;
			CountDownLatch los = new CountDownLatch(1);
			CountDownLatch fertig = new CountDownLatch(n);
			List<String> zeilen = java.util.Collections.synchronizedList(new ArrayList<>());
			AtomicLong chunks = new AtomicLong();
			AtomicLong bytes = new AtomicLong();
			AtomicLong wdh = new AtomicLong();
			long[] t0 = new long[1];
			for (int i = 0; i < n; i++) {
				final String token = tokens[i % tokens.length];
				final int nr = i;
				Thread t = new Thread(() -> {
					try {
						HttpQuelle q = new HttpQuelle(url, token, dataVersion, HttpEinstellungen.standard());
						long[] z = new long[1];
						ChunkEmpfaenger leer = new ChunkEmpfaenger() {
							@Override
							public boolean weiter() {
								return true;
							}

							@Override
							public boolean interessiert(int x, int zz, long zeit) {
								return true;
							}

							@Override
							public Ergebnis annehmen(QuellChunk c) throws InterruptedException {
								z[0]++;
								if (drossel > 0) {
									Thread.sleep(drossel);
								}
								return Ergebnis.VERARBEITET;
							}
						};
						los.await();
						long s = System.nanoTime();
						AbgleichBericht b = q.abgleichen(new int[] {0, 0}, leer);
						double sek = (System.nanoTime() - s) / 1e9;
						chunks.addAndGet(z[0]);
						bytes.addAndGet(b.bytes);
						wdh.addAndGet(b.wiederholungen);
						zeilen.add(String.format("  Client %d (%s): %.2f s, %d Chunks, %.1f MB, %d Anfragen, %d Wiederholungen, Dienstplatz je Region max %.2f s (Summe %.2f s), Puffer max %.1f MB%s%s", nr,
							token, sek, z[0], b.bytes / 1e6, b.anfragen, b.wiederholungen, b.platzNsMax / 1e9, b.platzNsSumme / 1e9, b.pufferSpitze / 1e6,
							b.abbruch != null ? ", ABBRUCH " + b.abbruch : "", b.meldungen.isEmpty() ? "" : " " + b.meldungen));
						q.schliessen();
					} catch (Exception e) {
						zeilen.add("  Client " + nr + " Fehler: " + e);
					} finally {
						fertig.countDown();
					}
				});
				t.start();
			}
			Thread.sleep(500);
			t0[0] = System.nanoTime();
			los.countDown();
			fertig.await();
			double s = (System.nanoTime() - t0[0]) / 1e9;
			Runtime rt = Runtime.getRuntime();
			System.out.printf("Heap der Messung: max %d MB, zuletzt belegt %d MB%n", rt.maxMemory() >> 20, (rt.totalMemory() - rt.freeMemory()) >> 20);
			System.out.printf("Runde %d: %d Clients parallel, gesamt %.2f s, %d Chunks, %.1f MB, %d Wiederholungen => %.0f Chunks/s, %.1f MB/s%n",
				runde, n, s, chunks.get(), bytes.get() / 1e6, wdh.get(), chunks.get() / s, bytes.get() / 1e6 / s);
			for (String z : zeilen) {
				System.out.println(z);
			}
		}
	}
}
