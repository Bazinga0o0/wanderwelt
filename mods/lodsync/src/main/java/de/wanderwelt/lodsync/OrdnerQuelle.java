package de.wanderwelt.lodsync;

import java.io.IOException;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;

/** Lokaler Ordner mit Region-Dateien. Jeder Abgleich liest alle Koepfe neu (billig, nur 8 KiB je Datei). */
public final class OrdnerQuelle implements ChunkQuelle {
	private final Path ordner;

	public OrdnerQuelle(Path ordner) {
		this.ordner = ordner;
	}

	@Override
	public String beschreibung() {
		return "ordner " + ordner;
	}

	@Override
	public AbgleichBericht abgleichen(int[] mitte, ChunkEmpfaenger empfaenger) throws InterruptedException {
		AbgleichBericht b = new AbgleichBericht();
		int[] fehlerDateien = new int[1];
		QuellIndex index;
		try {
			index = QuellIndex.lesen(ordner, fehlerDateien);
		} catch (IOException e) {
			b.abbruch = "Quelle nicht lesbar: " + e.getMessage();
			return b;
		}
		b.regionenFehler = fehlerDateien[0];
		b.chunksGesehen = index.eintraege.size();
		List<QuellIndex.Eintrag> kandidaten = new ArrayList<>();
		for (QuellIndex.Eintrag e : index.eintraege) {
			if (empfaenger.interessiert(e.chunkX(), e.chunkZ(), e.zeit())) {
				kandidaten.add(e);
			} else {
				b.chunksAbgelehnt++;
			}
		}
		kandidaten.sort(Comparator.comparingLong(e -> abstand(e, mitte)));
		for (QuellIndex.Eintrag e : kandidaten) {
			if (Thread.interrupted()) {
				throw new InterruptedException();
			}
			if (!empfaenger.weiter()) {
				b.gestoppt = true;
				break;
			}
			RegionDatei.Roh roh;
			try {
				roh = e.region().chunkLesen(e.lokalX(), e.lokalZ());
			} catch (IOException ex) {
				roh = null;
			}
			if (roh == null) {
				b.chunksUnlesbar++;
				continue;
			}
			b.chunksUebergeben++;
			if (empfaenger.annehmen(new QuellChunk(e.chunkX(), e.chunkZ(), e.zeit(), roh)) == ChunkEmpfaenger.Ergebnis.STOPP) {
				b.gestoppt = true;
				break;
			}
		}
		return b;
	}

	private static long abstand(QuellIndex.Eintrag e, int[] mitte) {
		long dx = e.chunkX() - mitte[0];
		long dz = e.chunkZ() - mitte[1];
		return dx * dx + dz * dz;
	}
}
