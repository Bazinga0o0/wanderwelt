package de.wanderwelt.lodsync;

import com.seibel.distanthorizons.api.objects.DhApiResult;
import java.io.IOException;
import java.lang.management.ManagementFactory;
import java.lang.management.MemoryPoolMXBean;
import java.lang.management.MemoryType;
import java.util.Map;
import java.util.TreeMap;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.function.Consumer;
import java.util.function.Supplier;
import net.minecraft.world.level.Level;

/**
 * Ein Arbeitsfaden je Lauf: holt Chunks aus der {@link ChunkQuelle}, wandelt sie um und reicht sie
 * mit Mindestabstand ({@code drosselung_ms}) an Distant Horizons weiter. Die Quelle sorgt fuer die
 * Reihenfolge "naechster zuerst" (von der Spielerposition aus), das entspricht DHs eigener Abarbeitung.
 */
final class Einspeiser {
	/** Nur zur Messung: nach einem Lauf warten, bis DH seine Warteschlange abgearbeitet hat. */
	private static final boolean MESSUNG = Boolean.getBoolean("lodsync.messung");

	private final Config config;
	private final ChunkQuelle quelle;
	private final Vorrang vorrang;
	private final DhBruecke dh;
	private final AtomicBoolean laeuft = new AtomicBoolean();
	private volatile Thread faden;
	private volatile String letzterBericht = "noch kein Lauf";
	private volatile boolean hoechstzahlErreicht;
	private volatile int letzteEingereiht;

	Einspeiser(Config config, ChunkQuelle quelle, Vorrang vorrang, DhBruecke dh) {
		this.config = config;
		this.quelle = quelle;
		this.vorrang = vorrang;
		this.dh = dh;
	}

	boolean laeuft() {
		return laeuft.get();
	}

	String bericht() {
		return letzterBericht;
	}

	/** Hat der letzte Lauf wegen {@code max_chunks} aufgehoert und dabei etwas eingereiht? Dann lohnt ein Folgelauf. */
	boolean folgelaufNoetig() {
		return hoechstzahlErreicht && letzteEingereiht > 0;
	}

	ChunkQuelle quelle() {
		return quelle;
	}

	/**
	 * Startet einen Lauf, falls keiner laeuft.
	 *
	 * @param spielerChunk liefert {chunkX, chunkZ} der Spielerposition (fuer die Reihenfolge)
	 * @param ausgabe nimmt Fortschritts- und Schlussmeldungen entgegen
	 */
	boolean starten(Supplier<int[]> spielerChunk, Consumer<String> ausgabe) {
		if (!laeuft.compareAndSet(false, true)) {
			return false;
		}
		int[] mitte = spielerChunk.get();
		Thread t = new Thread(() -> {
			try {
				lauf(mitte, ausgabe);
			} catch (InterruptedException e) {
				ausgabe.accept("Lauf abgebrochen");
			} catch (RuntimeException | Error e) {
				LodSyncClient.LOGGER.error("[lodsync] Lauf abgebrochen", e);
				ausgabe.accept("Lauf abgebrochen: " + e);
			} finally {
				laeuft.set(false);
			}
		}, "lodsync-einspeiser");
		t.setDaemon(true);
		faden = t;
		t.start();
		return true;
	}

	void stoppen() {
		Thread t = faden;
		if (t != null) {
			t.interrupt();
		}
	}

	private void lauf(int[] mitte, Consumer<String> ausgabe) throws InterruptedException {
		long start = System.nanoTime();
		hoechstzahlErreicht = false;
		letzteEingereiht = 0;
		Level level = dh.level();
		if (level == null) {
			ausgabe.accept("kein Overworld-Level bei DH bekannt, Lauf nicht gestartet");
			return;
		}
		Lauf lauf = new Lauf(level);
		long dhVorher = dh.verarbeitet();
		heapSpitzeZuruecksetzen();
		AbgleichBericht ab = quelle.abgleichen(mitte, lauf);
		for (String m : ab.meldungen) {
			ausgabe.accept("Quelle: " + m);
		}
		hoechstzahlErreicht = lauf.limitErreicht();
		letzteEingereiht = lauf.eingereiht;
		ausgabe.accept("Quelle " + quelle.beschreibung() + ": " + ab.zusammenfassung());
		if (ab.abbruch != null) {
			String text = (ab.datenversionFalsch ? "WARNUNG Datenversion: " : "Quelle meldet: ") + ab.abbruch;
			ausgabe.accept(text);
			if (lauf.eingereiht == 0) {
				letzterBericht = "keine Chunks: " + ab.abbruch;
				return;
			}
		}

		boolean abgebrochen = lauf.abgebrochen || Thread.currentThread().isInterrupted();
		double sekunden = (System.nanoTime() - start) / 1e9;
		double pushSekunden = lauf.eingereiht > 1 ? (lauf.letzterPush - lauf.ersterPush) / 1e9 : 0;
		String durchsatz = pushSekunden > 0
			? String.format("%.1f Chunks/s (Einreihen, %d in %.2f s)", (lauf.eingereiht - 1) / pushSekunden, lauf.eingereiht, pushSekunden)
			: "-";
		letzterBericht = String.format(
			"%s: %d eingereiht, %d DH-Fehler, verworfen %s, Gesamtdauer %.2f s, Umwandeln %.0f ms gesamt (%.2f ms/Chunk), Durchsatz %s, von DH als verarbeitet gemeldet seit Start: %d, Heap-Spitze %.0f MB (Summe der Pool-Spitzen im Lauf, ganzer Client)",
			abgebrochen ? "abgebrochen" : "fertig", lauf.eingereiht, lauf.dhFehler, lauf.verworfen, sekunden,
			lauf.umwandelnNs / 1e6, lauf.eingereiht > 0 ? lauf.umwandelnNs / 1e6 / lauf.eingereiht : 0.0, durchsatz,
			dh.verarbeitet() - dhVorher, heapSpitze() / 1048576.0);
		ausgabe.accept(letzterBericht);
		if (!MESSUNG || lauf.eingereiht == 0 || abgebrochen) {
			return;
		}

		// Nachlauf (nur zur Messung): DH arbeitet die Warteschlange langsamer ab, als wir einreihen.
		// Warten, bis 20 s lang kein Chunk mehr als verarbeitet gemeldet wurde.
		long wartStart = System.nanoTime();
		while (System.nanoTime() - dh.letzteVerarbeitungNs() < 20_000_000_000L
			&& System.nanoTime() - wartStart < 600_000_000_000L) {
			Thread.sleep(500);
		}
		long ereignisse = dh.verarbeitet() - dhVorher;
		double ende = (dh.letzteVerarbeitungNs() - start) / 1e9;
		String nachlauf = String.format(
			"DH-Verarbeitung abgeschlossen: %d von %d eingereihten Chunks als verarbeitet gemeldet, letzte Meldung %.1f s nach Start (Ende zu Ende %.1f Chunks/s; fehlende = von DH als unveraendert oder wegen voller Warteschlange verworfen)",
			ereignisse, lauf.eingereiht, ende, ende > 0 ? ereignisse / ende : 0.0);
		letzterBericht = letzterBericht + " || " + nachlauf;
		ausgabe.accept(nachlauf);
	}

	private static void heapSpitzeZuruecksetzen() {
		for (MemoryPoolMXBean p : ManagementFactory.getMemoryPoolMXBeans()) {
			if (p.getType() == MemoryType.HEAP) {
				p.resetPeakUsage();
			}
		}
	}

	/** Summe der Spitzen der Heap-Pools seit dem Zuruecksetzen (obere Schranke der Spitze des Heaps; zaehlt Muell mit). */
	private static long heapSpitze() {
		long summe = 0;
		for (MemoryPoolMXBean p : ManagementFactory.getMemoryPoolMXBeans()) {
			if (p.getType() == MemoryType.HEAP && p.getPeakUsage() != null) {
				summe += p.getPeakUsage().getUsed();
			}
		}
		return summe;
	}

	/** Zustand eines Laufs; nimmt die Chunks der Quelle entgegen. */
	private final class Lauf implements ChunkEmpfaenger {
		final Level level;
		final Map<String, Integer> verworfen = new TreeMap<>();
		final long drosselNs = config.drosselungMs * 1_000_000L;
		int angenommen;
		int eingereiht;
		int dhFehler;
		long letzter;
		long ersterPush;
		long letzterPush;
		long umwandelnNs;
		boolean abgebrochen;

		Lauf(Level level) {
			this.level = level;
		}

		boolean limitErreicht() {
			return angenommen >= config.maxChunks;
		}

		@Override
		public int platz() {
			return Math.max(0, config.maxChunks - angenommen);
		}

		@Override
		public boolean weiter() {
			if (Thread.currentThread().isInterrupted() || dh.level() != level) {
				abgebrochen = true;
				return false;
			}
			return !limitErreicht();
		}

		@Override
		public void neuerVerlauf() {
			vorrang.eingespeistVergessen();
		}

		@Override
		public boolean interessiert(int chunkX, int chunkZ, long zeit) {
			return vorrang.darfEinspeisen(chunkX, chunkZ, zeit);
		}

		@Override
		public Ergebnis annehmen(QuellChunk c) throws InterruptedException {
			// kann sich seit der Auswahl geaendert haben (Spieler hat den Chunk inzwischen live geladen)
			if (!vorrang.darfEinspeisen(c.chunkX(), c.chunkZ(), c.zeit())) {
				verworfen.merge("Vorrang (inzwischen live)", 1, Integer::sum);
				return Ergebnis.VERARBEITET;
			}
			angenommen++;
			ChunkUmwandler.Ergebnis erg;
			long t0 = System.nanoTime();
			try {
				erg = ChunkUmwandler.ausRoh(level, c.roh(), c.chunkX(), c.chunkZ());
			} catch (IOException | RuntimeException ex) {
				verworfen.merge("Fehler beim Lesen/Umwandeln: " + ex.getClass().getSimpleName(), 1, Integer::sum);
				return Ergebnis.VERARBEITET; // kaputte Daten heilen erst mit neuem Zeitstempel
			}
			umwandelnNs += System.nanoTime() - t0;
			if (erg.chunk() == null) {
				verworfen.merge(erg.grund(), 1, Integer::sum);
				return Ergebnis.VERARBEITET;
			}
			// Drosselung: Mindestabstand zwischen zwei Einreihungen
			long warten = letzter + drosselNs - System.nanoTime();
			if (letzter != 0 && warten > 0) {
				try {
					Thread.sleep(warten / 1_000_000L, (int) (warten % 1_000_000L));
				} catch (InterruptedException ie) {
					Thread.currentThread().interrupt();
					abgebrochen = true;
					return Ergebnis.STOPP;
				}
			}
			// Umwandeln und Warten dauern: der Spieler kann den Chunk inzwischen live geladen haben, dann nicht ueberschreiben
			if (!vorrang.darfEinspeisen(c.chunkX(), c.chunkZ(), c.zeit())) {
				verworfen.merge("Vorrang (inzwischen live)", 1, Integer::sum);
				angenommen--; // zaehlt nicht gegen die Hoechstzahl
				return Ergebnis.VERARBEITET;
			}
			DhApiResult<Void> r = null;
			for (int versuch = 0; versuch < 40; versuch++) {
				r = dh.einspeisen(erg.chunk());
				if (r.success) {
					break;
				}
				try {
					Thread.sleep(250);
				} catch (InterruptedException ie) {
					Thread.currentThread().interrupt();
					abgebrochen = true;
					return Ergebnis.STOPP;
				}
			}
			letzter = System.nanoTime();
			if (r != null && r.success) {
				eingereiht++;
				vorrang.eingespeist(c.chunkX(), c.chunkZ(), c.zeit());
				if (ersterPush == 0) {
					ersterPush = letzter;
				}
				letzterPush = letzter;
				return Ergebnis.VERARBEITET;
			}
			dhFehler++;
			verworfen.merge("DH lehnt ab: " + (r == null ? "?" : r.message), 1, Integer::sum);
			return Ergebnis.FEHLER;
		}
	}
}
