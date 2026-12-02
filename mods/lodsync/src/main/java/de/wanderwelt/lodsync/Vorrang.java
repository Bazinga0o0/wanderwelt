package de.wanderwelt.lodsync;

import java.util.HashMap;
import java.util.HashSet;
import java.util.Map;
import java.util.Set;

/**
 * Vorrangregel (reine Logik, ohne Minecraft/DH): Ein Chunk aus der Quelle wird nur eingespeist,
 * wenn sein Zeitstempel (Sekunden, Kopf der .mca-Datei) neuer ist als der Stand, den der Client
 * selbst zuletzt live gesehen hat. Chunks, die der Client gerade geladen hat, gehen immer vor.
 * Zusaetzlich wird derselbe Quellstand nicht zweimal eingespeist.
 *
 * <p>Alle Zeiten sind Sekunden (Unix). "Nie gesehen" ist {@link #NIE}.
 */
public final class Vorrang {
	public static final long NIE = Long.MIN_VALUE;

	private final Map<Long, Long> zuletztLive = new HashMap<>();
	private final Set<Long> geradeGeladen = new HashSet<>();
	private final Map<Long, Long> eingespeist = new HashMap<>();

	public static long schluessel(int chunkX, int chunkZ) {
		return ((long) chunkX << 32) | (chunkZ & 0xFFFFFFFFL);
	}

	/** Der Client hat den Chunk live geladen (ClientChunkEvents.CHUNK_LOAD). */
	public synchronized void liveGeladen(int chunkX, int chunkZ, long jetztSekunden) {
		long k = schluessel(chunkX, chunkZ);
		geradeGeladen.add(k);
		zuletztLive.merge(k, jetztSekunden, Math::max);
	}

	/**
	 * Der Client hat den Chunk entladen. Der Live-Stand gilt bis zur Entladung, daher zaehlt die
	 * Entladezeit als letzter Live-Stand.
	 */
	public synchronized void liveEntladen(int chunkX, int chunkZ, long jetztSekunden) {
		long k = schluessel(chunkX, chunkZ);
		geradeGeladen.remove(k);
		zuletztLive.merge(k, jetztSekunden, Math::max);
	}

	public synchronized boolean istGeradeGeladen(int chunkX, int chunkZ) {
		return geradeGeladen.contains(schluessel(chunkX, chunkZ));
	}

	public synchronized long zuletztLive(int chunkX, int chunkZ) {
		return zuletztLive.getOrDefault(schluessel(chunkX, chunkZ), NIE);
	}

	/** Darf der Quellstand mit diesem Zeitstempel jetzt eingespeist werden? */
	public synchronized boolean darfEinspeisen(int chunkX, int chunkZ, long quellZeit) {
		long k = schluessel(chunkX, chunkZ);
		if (geradeGeladen.contains(k)) {
			return false;
		}
		Long live = zuletztLive.get(k);
		if (live != null && quellZeit <= live) {
			return false;
		}
		Long schon = eingespeist.get(k);
		return schon == null || quellZeit > schon;
	}

	/** Vermerkt, dass dieser Quellstand eingereiht wurde. */
	public synchronized void eingespeist(int chunkX, int chunkZ, long quellZeit) {
		eingespeist.merge(schluessel(chunkX, chunkZ), quellZeit, Math::max);
	}

	/**
	 * Vergisst, welche Quellstaende schon eingespeist wurden (die Quelle hat einen anderen Verlauf, etwa einen
	 * zurueckgeholten aelteren Stand); die Live-Staende bleiben.
	 */
	public synchronized void eingespeistVergessen() {
		eingespeist.clear();
	}

	/** Alles vergessen (z. B. beim Wechsel der Welt). */
	public synchronized void zuruecksetzen() {
		zuletztLive.clear();
		geradeGeladen.clear();
		eingespeist.clear();
	}
}
