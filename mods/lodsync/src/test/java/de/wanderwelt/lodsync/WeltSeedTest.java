package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertNull;

import net.minecraft.world.level.biome.BiomeManager;
import org.junit.jupiter.api.Test;

/** Liest den Seed-Hash aus der echten {@link BiomeManager}-Klasse von Minecraft 26.2 (Access Widener). */
class WeltSeedTest {
	@Test
	void liestDenSeedDerEchtenKlasse() {
		for (long seed : new long[] {0L, 1L, -1L, 123456789012345L, Long.MIN_VALUE, Long.MAX_VALUE}) {
			assertEquals(seed, WeltSeed.lesen(new BiomeManager(null, seed)));
		}
	}

	@Test
	void liestDenGehashtenSeedWieDerClientIhnBekommt() {
		long hash = BiomeManager.obfuscateSeed(42L);
		assertEquals(hash, WeltSeed.lesen(new BiomeManager(null, hash)));
		assertNotEquals(WeltSeed.lesen(new BiomeManager(null, BiomeManager.obfuscateSeed(43L))), WeltSeed.lesen(new BiomeManager(null, hash)));
	}

	@Test
	void withDifferentSourceBehaeltDenSeed() {
		BiomeManager b = new BiomeManager(null, 99L).withDifferentSource(null);
		assertEquals(99L, WeltSeed.lesen(b));
	}

	@Test
	void keinLevelKeinSeed() {
		assertNull(WeltSeed.lesen((Object) null));
		assertNull(WeltSeed.lesen("kein Level"));
		assertNull(WeltSeed.lesen((BiomeManager) null));
	}

	@Test
	void kennungAusEchtemSeed() {
		long hash = BiomeManager.obfuscateSeed(7L);
		String kennung = WeltOrdner.kennung(WeltSeed.lesen(new BiomeManager(null, hash)));
		assertEquals(WeltOrdner.kennung(hash), kennung);
		assertEquals(16, kennung.length());
	}
}
