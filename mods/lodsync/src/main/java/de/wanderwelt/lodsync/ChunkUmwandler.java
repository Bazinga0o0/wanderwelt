package de.wanderwelt.lodsync;

import java.io.ByteArrayInputStream;
import java.io.DataInputStream;
import java.io.IOException;
import java.util.EnumSet;
import net.minecraft.SharedConstants;
import net.minecraft.nbt.CompoundTag;
import net.minecraft.nbt.NbtIo;
import net.minecraft.nbt.NbtUtils;
import net.minecraft.world.level.ChunkPos;
import net.minecraft.world.level.Level;
import net.minecraft.world.level.block.Block;
import net.minecraft.world.level.chunk.LevelChunk;
import net.minecraft.world.level.chunk.LevelChunkSection;
import net.minecraft.world.level.chunk.UpgradeData;
import net.minecraft.world.level.chunk.status.ChunkStatus;
import net.minecraft.world.level.chunk.storage.RegionFileVersion;
import net.minecraft.world.level.chunk.storage.SerializableChunkData;
import net.minecraft.world.level.levelgen.Heightmap;
import net.minecraft.world.level.material.Fluid;
import net.minecraft.world.ticks.LevelChunkTicks;

/**
 * Wandelt Chunk-NBT aus einer .mca-Datei mit Minecrafts eigenem Code in einen {@link LevelChunk}
 * um: Entpacken ueber {@link RegionFileVersion}, Einlesen ueber
 * {@link SerializableChunkData#parse}, Aufbau der Abschnitte wie in {@code SerializableChunkData.read}
 * (die Methode selbst braucht einen ServerLevel und scheidet auf dem Client aus).
 * Licht wird nicht uebernommen, das berechnet Distant Horizons selbst.
 */
public final class ChunkUmwandler {
	private ChunkUmwandler() {
	}

	/** Ergebnis eines Versuchs: entweder ein Chunk oder ein Grund fuer das Verwerfen. */
	public record Ergebnis(LevelChunk chunk, String grund) {
		public static Ergebnis ok(LevelChunk c) {
			return new Ergebnis(c, null);
		}

		public static Ergebnis verworfen(String grund) {
			return new Ergebnis(null, grund);
		}
	}

	/** Entpackt die Rohdaten (deflate, gzip, keine, lz4) zu NBT. */
	public static CompoundTag nbtLesen(RegionDatei.Roh roh) throws IOException {
		RegionFileVersion v = RegionFileVersion.fromId(roh.version());
		if (v == null || v == RegionFileVersion.VERSION_CUSTOM) {
			throw new IOException("unbekannte Kompressionsversion " + roh.version());
		}
		try (DataInputStream in = new DataInputStream(v.wrap(new ByteArrayInputStream(roh.daten())))) {
			return NbtIo.read(in);
		}
	}

	/**
	 * Baut aus dem NBT einen Chunk fuer {@code level}. Verworfen werden: nicht fertige Chunks
	 * (Status nicht "full"), Chunks einer anderen Datenversion (kein Datenfixer) und Chunks, deren
	 * Koordinaten nicht zur Erwartung passen.
	 */
	public static Ergebnis umwandeln(Level level, CompoundTag nbt, int erwartetX, int erwartetZ) {
		int aktuell = SharedConstants.getCurrentVersion().dataVersion().version();
		int version = NbtUtils.getDataVersion(nbt);
		if (version != aktuell) {
			return Ergebnis.verworfen("DataVersion " + version + " != " + aktuell);
		}
		if (SerializableChunkData.getChunkStatusFromTag(nbt) != ChunkStatus.FULL) {
			return Ergebnis.verworfen("Status nicht full");
		}
		SerializableChunkData daten = SerializableChunkData.parse(level, level.palettedContainerFactory(), nbt);
		if (daten == null) {
			return Ergebnis.verworfen("parse lieferte null");
		}
		ChunkPos pos = daten.chunkPos();
		if (pos.x() != erwartetX || pos.z() != erwartetZ) {
			return Ergebnis.verworfen("Koordinaten " + pos.x() + "," + pos.z() + " statt " + erwartetX + "," + erwartetZ);
		}

		LevelChunkSection[] abschnitte = new LevelChunkSection[level.getSectionsCount()];
		for (SerializableChunkData.SectionData s : daten.sectionData()) {
			if (s.chunkSection() != null) {
				abschnitte[level.getSectionIndexFromSectionY(s.y())] = s.chunkSection();
			}
		}
		LevelChunk chunk = new LevelChunk(
			level, pos, UpgradeData.EMPTY,
			new LevelChunkTicks<Block>(), new LevelChunkTicks<Fluid>(),
			daten.inhabitedTime(), abschnitte, null, null);
		chunk.setLightCorrect(false);
		// Hoehenkarten aus den Bloecken berechnen; DH greift darauf zurueck
		Heightmap.primeHeightmaps(chunk, EnumSet.copyOf(ChunkStatus.FULL.heightmapsAfter()));
		return Ergebnis.ok(chunk);
	}

	/** Ist der Chunk im Eintrag lesbar, von passender Datenversion und fertig (Status full)? */
	public static boolean istFertig(QuellIndex.Eintrag e) {
		try {
			RegionDatei.Roh roh = e.region().chunkLesen(e.lokalX(), e.lokalZ());
			if (roh == null) {
				return false;
			}
			CompoundTag nbt = nbtLesen(roh);
			return NbtUtils.getDataVersion(nbt) == SharedConstants.getCurrentVersion().dataVersion().version()
				&& SerializableChunkData.getChunkStatusFromTag(nbt) == ChunkStatus.FULL;
		} catch (IOException | RuntimeException ex) {
			return false;
		}
	}

	/** Gesamtweg fuer die Rohdaten eines Chunks (Ordner- und HTTP-Quelle): entpacken, umwandeln. */
	public static Ergebnis ausRoh(Level level, RegionDatei.Roh roh, int chunkX, int chunkZ) throws IOException {
		return umwandeln(level, nbtLesen(roh), chunkX, chunkZ);
	}

	/** Bequemer Gesamtweg fuer einen Eintrag des Index. */
	public static Ergebnis ausEintrag(Level level, QuellIndex.Eintrag e) throws IOException {
		RegionDatei.Roh roh = e.region().chunkLesen(e.lokalX(), e.lokalZ());
		if (roh == null) {
			return Ergebnis.verworfen("Eintrag nicht lesbar");
		}
		CompoundTag nbt = nbtLesen(roh);
		return umwandeln(level, nbt, e.chunkX(), e.chunkZ());
	}
}
