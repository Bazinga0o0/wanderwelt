package de.wanderwelt.lodsync;

import java.io.IOException;
import java.nio.file.DirectoryStream;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;

/** Verzeichnis einer lokalen Quelle: welche Chunks mit welchem Zeitstempel vorhanden sind. */
public final class QuellIndex {
	/** Ein Chunk der Quelle. {@code zeit} in Sekunden. */
	public record Eintrag(int chunkX, int chunkZ, long zeit, RegionDatei region, int lokalX, int lokalZ) {
	}

	public final Path ordner;
	public final List<Eintrag> eintraege;

	private QuellIndex(Path ordner, List<Eintrag> eintraege) {
		this.ordner = ordner;
		this.eintraege = eintraege;
	}

	/**
	 * Findet den Ordner mit den Region-Dateien: der Ordner selbst, {@code region/} darin oder
	 * {@code dimensions/minecraft/overworld/region/}. Null, wenn nichts passt.
	 */
	public static Path regionOrdner(Path quelle) {
		Path[] kandidaten = {
			quelle,
			quelle.resolve("region"),
			quelle.resolve("dimensions").resolve("minecraft").resolve("overworld").resolve("region")
		};
		for (Path k : kandidaten) {
			if (Files.isDirectory(k) && enthaeltRegionen(k)) {
				return k;
			}
		}
		return null;
	}

	private static boolean enthaeltRegionen(Path ordner) {
		try (DirectoryStream<Path> ds = Files.newDirectoryStream(ordner, "r.*.*.mca")) {
			for (Path p : ds) {
				if (RegionDatei.regionAusName(p.getFileName().toString()) != null) {
					return true;
				}
			}
		} catch (IOException e) {
			return false;
		}
		return false;
	}

	/** Liest alle Koepfe. Unlesbare Dateien werden uebersprungen (Anzahl in {@code fehler[0]}). */
	public static QuellIndex lesen(Path quelle, int[] fehler) throws IOException {
		Path ordner = regionOrdner(quelle);
		if (ordner == null) {
			throw new IOException("keine Region-Dateien in " + quelle);
		}
		List<Eintrag> liste = new ArrayList<>();
		try (DirectoryStream<Path> ds = Files.newDirectoryStream(ordner, "r.*.*.mca")) {
			for (Path p : ds) {
				if (RegionDatei.regionAusName(p.getFileName().toString()) == null) {
					continue;
				}
				try {
					RegionDatei r = RegionDatei.kopfLesen(p);
					for (int z = 0; z < 32; z++) {
						for (int x = 0; x < 32; x++) {
							if (r.vorhanden(x, z)) {
								liste.add(new Eintrag(r.regionX * 32 + x, r.regionZ * 32 + z, r.zeit(x, z) & 0xFFFFFFFFL, r, x, z));
							}
						}
					}
				} catch (IOException e) {
					if (fehler != null) {
						fehler[0]++;
					}
				}
			}
		}
		return new QuellIndex(ordner, liste);
	}
}
