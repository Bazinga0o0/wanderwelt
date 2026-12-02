package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.ByteArrayOutputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.nio.file.Files;
import java.nio.file.Path;
import net.minecraft.nbt.CompoundTag;
import net.minecraft.nbt.NbtIo;
import net.minecraft.world.level.chunk.storage.RegionFileVersion;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

class ConfigAndKompressionTest {
	@TempDir
	Path tmp;

	@Test
	void fehlendeDateiGibtStandardwerteUndNimmtDenStarter() {
		Config c = Config.laden(tmp.resolve("gibtsnicht.json"));
		assertTrue(c.aktiv());
		assertTrue(c.istStarter());
		assertEquals(12, c.drosselungMs);
		assertEquals(2000, c.maxChunks);
	}

	@Test
	void werteWerdenBegrenzt() throws IOException {
		Path f = tmp.resolve("c.json");
		Files.writeString(f, "{\"quelle\":\"x\",\"drosselung_ms\":0,\"max_chunks\":99999999}");
		Config c = Config.laden(f);
		assertTrue(c.aktiv());
		assertEquals(1, c.drosselungMs);
		assertEquals(1_000_000, c.maxChunks);
		Files.writeString(f, "{\"quelle\":\"x\",\"drosselung_ms\":99999,\"max_chunks\":-5}");
		c = Config.laden(f);
		assertEquals(1000, c.drosselungMs);
		assertEquals(1, c.maxChunks);
	}

	@Test
	void kaputtesJsonGibtStandardwerte() throws IOException {
		Path f = tmp.resolve("c.json");
		Files.writeString(f, "{ das ist kein json");
		Config c = Config.laden(f);
		assertTrue(c.istStarter(), "Standardwerte: Quelle Starter");
		Files.writeString(f, "");
		assertTrue(Config.laden(f).istStarter());
		Files.writeString(f, "{\"quelle\":null}");
		assertTrue(Config.laden(f).istStarter());
	}

	private static byte[] packen(RegionFileVersion v, CompoundTag tag) throws IOException {
		ByteArrayOutputStream roh = new ByteArrayOutputStream();
		try (OutputStream o = v.wrap(roh); DataOutputStream d = new DataOutputStream(o)) {
			NbtIo.write(tag, d);
		}
		return roh.toByteArray();
	}

	@Test
	void alleKompressionsartenWerdenMitMinecraftsEigenemCodeEntpackt() throws IOException {
		CompoundTag t = new CompoundTag();
		t.putInt("xPos", -7);
		t.putString("Status", "minecraft:full");
		for (RegionFileVersion v : new RegionFileVersion[] {
			RegionFileVersion.VERSION_GZIP, RegionFileVersion.VERSION_DEFLATE,
			RegionFileVersion.VERSION_NONE, RegionFileVersion.VERSION_LZ4}) {
			CompoundTag gelesen = ChunkUmwandler.nbtLesen(new RegionDatei.Roh(v.getId(), packen(v, t)));
			assertEquals(t, gelesen, "Version " + v.getId());
		}
	}

	@Test
	void unbekannteOderBenutzerdefinierteKompressionWirdAbgelehnt() {
		assertThrows(IOException.class, () -> ChunkUmwandler.nbtLesen(new RegionDatei.Roh(99, new byte[] {1})));
		assertThrows(IOException.class, () -> ChunkUmwandler.nbtLesen(new RegionDatei.Roh(127, new byte[] {1})));
	}

	@Test
	void kaputteDatenWerfenIOException() {
		assertThrows(IOException.class, () -> ChunkUmwandler.nbtLesen(new RegionDatei.Roh(2, new byte[] {1, 2, 3, 4})));
	}
}
