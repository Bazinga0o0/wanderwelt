package de.wanderwelt.lodsync;

import com.seibel.distanthorizons.api.DhApi;
import com.seibel.distanthorizons.api.interfaces.data.IDhApiTerrainDataCache;
import com.seibel.distanthorizons.api.interfaces.data.IDhApiTerrainDataRepo;
import com.seibel.distanthorizons.api.interfaces.world.IDhApiLevelWrapper;
import com.seibel.distanthorizons.api.methods.events.DhApiEventRegister;
import com.seibel.distanthorizons.api.methods.events.abstractEvents.DhApiChunkModifiedEvent;
import com.seibel.distanthorizons.api.methods.events.abstractEvents.DhApiLevelLoadEvent;
import com.seibel.distanthorizons.api.methods.events.abstractEvents.DhApiLevelUnloadEvent;
import com.seibel.distanthorizons.api.methods.events.sharedParameterObjects.DhApiEventParam;
import com.seibel.distanthorizons.api.objects.DhApiResult;
import com.seibel.distanthorizons.api.objects.data.DhApiTerrainDataPoint;
import java.util.concurrent.atomic.AtomicLong;
import net.minecraft.world.level.Level;
import net.minecraft.world.level.chunk.LevelChunk;

/**
 * Alles, was die Distant-Horizons-API anfasst. Diese Klasse wird nur geladen, wenn DH vorhanden
 * ist (siehe {@link LodSyncClient}); ohne DH wird sie nie angefasst.
 */
final class DhBruecke {
	private volatile IDhApiLevelWrapper overworld;
	private volatile Level overworldLevel;
	private final AtomicLong verarbeitet = new AtomicLong();
	private volatile long letzteVerarbeitungNs = System.nanoTime();

	/** Meldet sich bei DH an. Gibt false zurueck, wenn eine Anmeldung abgelehnt wurde. */
	boolean registrieren() {
		boolean ok = true;
		ok &= pruefe("LevelLoad", DhApiEventRegister.on(DhApiLevelLoadEvent.class, new DhApiLevelLoadEvent() {
			@Override
			public void onLevelLoad(DhApiEventParam<EventParam> input) {
				levelGeladen(input.value.levelWrapper);
			}
		}));
		ok &= pruefe("LevelUnload", DhApiEventRegister.on(DhApiLevelUnloadEvent.class, new DhApiLevelUnloadEvent() {
			@Override
			public void onLevelUnload(DhApiEventParam<EventParam> input) {
				if (input.value.levelWrapper == overworld) {
					LodSyncClient.LOGGER.info("[lodsync] DH-Level entladen: {}", input.value.levelWrapper.getDimensionName());
					overworld = null;
					overworldLevel = null;
				}
			}
		}));
		// nur zur Messung: DH meldet, wenn ein Chunk (auch einer von uns) in die LOD-Daten uebernommen ist
		ok &= pruefe("ChunkModified", DhApiEventRegister.on(DhApiChunkModifiedEvent.class, new DhApiChunkModifiedEvent() {
			@Override
			public void onChunkModified(DhApiEventParam<EventParam> input) {
				verarbeitet.incrementAndGet();
				letzteVerarbeitungNs = System.nanoTime();
			}
		}));
		return ok;
	}

	private static boolean pruefe(String name, DhApiResult<Void> r) {
		if (!r.success) {
			LodSyncClient.LOGGER.warn("[lodsync] DH-Anmeldung {} abgelehnt: {}", name, r.message);
		}
		return r.success;
	}

	private void levelGeladen(IDhApiLevelWrapper wrapper) {
		Object mc = wrapper.getWrappedMcObject();
		String dim = wrapper.getDimensionName();
		boolean istOverworld = mc instanceof Level l ? l.dimension() == Level.OVERWORLD : "minecraft:overworld".equals(dim);
		LodSyncClient.LOGGER.info("[lodsync] DH-Level geladen: {} (Typ {}, Overworld: {})", dim, wrapper.getLevelType(), istOverworld);
		if (istOverworld && mc instanceof Level l) {
			overworld = wrapper;
			overworldLevel = l;
		}
	}

	boolean bereit() {
		return overworld != null && overworldLevel != null && DhApi.Delayed.terrainRepo != null;
	}

	Level level() {
		return overworldLevel;
	}

	long letzteVerarbeitungNs() {
		return letzteVerarbeitungNs;
	}

	long verarbeitet() {
		return verarbeitet.get();
	}

	/** Reiht den Chunk bei DH ein. {@code success} heisst nur "eingereiht". */
	DhApiResult<Void> einspeisen(LevelChunk chunk) {
		IDhApiLevelWrapper w = overworld;
		Level l = overworldLevel;
		IDhApiTerrainDataRepo repo = DhApi.Delayed.terrainRepo;
		if (w == null || l == null || repo == null) {
			return DhApiResult.createFail("DH nicht bereit");
		}
		return repo.overwriteChunkDataAsync(w, new Object[] {chunk, l});
	}

	/**
	 * Liest die LOD-Daten eines Chunks (frischer Cache, damit nichts Altes gelesen wird) und
	 * fasst sie in einer Zeile zusammen: Mittelspalte und Summen ueber alle 16x16 Spalten.
	 */
	String probe(int chunkX, int chunkZ) {
		IDhApiLevelWrapper w = overworld;
		IDhApiTerrainDataRepo repo = DhApi.Delayed.terrainRepo;
		if (w == null || repo == null) {
			return "DH nicht bereit";
		}
		IDhApiTerrainDataCache cache = repo.createSoftCache();
		StringBuilder sb = new StringBuilder();
		int bx = chunkX * 16 + 8;
		int bz = chunkZ * 16 + 8;
		DhApiResult<DhApiTerrainDataPoint[]> spalte = repo.getColumnDataAtBlockPos(w, bx, bz, cache);
		sb.append("spalte(").append(bx).append(',').append(bz).append(")=");
		if (!spalte.success) {
			sb.append("Fehler: ").append(spalte.message);
		} else if (spalte.payload == null || spalte.payload.length == 0) {
			sb.append("keine Daten");
		} else {
			DhApiTerrainDataPoint[] p = spalte.payload;
			DhApiTerrainDataPoint o = oberflaeche(p);
			sb.append("n=").append(p.length);
			if (o == null) {
				sb.append(" nur Luft");
			} else {
				sb.append(" oberflaeche=").append(o.topYBlockPos).append(" block=").append(o.blockStateWrapper.getSerialString())
					.append(" licht(himmel/block)=").append(o.skyLightLevel).append('/').append(o.blockLightLevel);
			}
		}
		DhApiResult<DhApiTerrainDataPoint[][][]> chunk = repo.getAllTerrainDataAtChunkPos(w, chunkX, chunkZ, cache);
		sb.append(" | chunk: ");
		if (!chunk.success) {
			sb.append("Fehler: ").append(chunk.message);
		} else if (chunk.payload == null) {
			sb.append("keine Daten");
		} else {
			int spalten = 0;
			long summe = 0;
			int max = Integer.MIN_VALUE;
			for (DhApiTerrainDataPoint[][] reihe : chunk.payload) {
				if (reihe == null) {
					continue;
				}
				for (DhApiTerrainDataPoint[] s : reihe) {
					DhApiTerrainDataPoint o = oberflaeche(s);
					if (o != null) {
						spalten++;
						summe += o.topYBlockPos;
						max = Math.max(max, o.topYBlockPos);
					}
				}
			}
			sb.append("spalten=").append(spalten);
			if (spalten > 0) {
				sb.append(" summeOberflaeche=").append(summe).append(" maxOberflaeche=").append(max);
			}
		}
		return sb.toString();
	}

	/** Oberster Datenpunkt der Spalte, der nicht Luft ist (Spalten sind von oben nach unten sortiert). */
	private static DhApiTerrainDataPoint oberflaeche(DhApiTerrainDataPoint[] spalte) {
		if (spalte == null) {
			return null;
		}
		for (DhApiTerrainDataPoint p : spalte) {
			if (p != null && p.blockStateWrapper != null && !p.blockStateWrapper.isAir()) {
				return p;
			}
		}
		return null;
	}
}
