package de.wanderwelt.lodsync;

import net.minecraft.world.level.Level;
import net.minecraft.world.level.biome.BiomeManager;

/**
 * Liest den gehashten Weltseed, den der Server dem Client schickt (nicht den Seed selbst; er ist ein
 * SHA-256-Hash, {@link BiomeManager#obfuscateSeed(long)}). Er steckt im privaten Feld
 * {@code BiomeManager.biomeZoomSeed}, das per Access Widener ({@code wanderwelt-lodsync.accesswidener})
 * lesbar gemacht wird. Gleicher Weltseed = gleiche Kennung; er ist in allen Dimensionen einer Welt gleich.
 */
final class WeltSeed {
	private WeltSeed() {
	}

	/** Der Seed-Hash des Levels oder {@code null}, wenn {@code mcLevel} kein Level ist oder der Zugriff scheitert. */
	static Long lesen(Object mcLevel) {
		if (!(mcLevel instanceof Level level)) {
			return null;
		}
		try {
			return lesen(level.getBiomeManager());
		} catch (RuntimeException | LinkageError e) {
			return null;
		}
	}

	/** Der Seed-Hash des {@link BiomeManager} oder {@code null} (z. B. wenn der Access Widener nicht greift). */
	static Long lesen(BiomeManager biomeManager) {
		if (biomeManager == null) {
			return null;
		}
		try {
			return biomeManager.biomeZoomSeed;
		} catch (LinkageError e) { // IllegalAccessError, falls der Access Widener nicht angewandt wurde
			return null;
		}
	}
}
