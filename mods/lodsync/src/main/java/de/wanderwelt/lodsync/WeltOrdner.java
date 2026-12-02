package de.wanderwelt.lodsync;

import java.io.File;

/**
 * Reine Pfadbildung fuer den Ordner je Welt. Distant Horizons legt Mehrspieler-LODs unter
 * {@code <Spielordner>/Distant_Horizons_server_data/<Server>/<Dimension>} ab; die Welt kommt im Namen nicht vor.
 * Hier wird daraus {@code .../Distant_Horizons_server_data/<Server>@<hex>/<Dimension>} (hex = gehashter Weltseed,
 * 16 Stellen, klein). DH schreibt den Servernamen prozentkodiert (kein {@code @} darin), ein Servername kann also
 * nie mit einem Namen mit Welt-Kennung zusammenfallen. Diese Klasse legt nichts auf der Platte an und fasst keine Datei an.
 */
final class WeltOrdner {
	/** Name des DH-Ordners fuer Mehrspieler-Daten ({@code ClientOnlySaveStructure.SERVER_DATA_FOLDER_NAME}). */
	static final String DATEN_ORDNER = "Distant_Horizons_server_data";

	private WeltOrdner() {
	}

	/** Die Kennung: der Seed-Hash als 16 Stellen Hex, klein. */
	static String kennung(long seedHash) {
		return String.format("%016x", seedHash);
	}

	/** Gekuerzte Form fuer das Log (die ersten 6 Stellen). */
	static String kurz(long seedHash) {
		return kennung(seedHash).substring(0, 6) + "...";
	}

	/**
	 * Neuer Pfad oder {@code null}, wenn der aktuelle Pfad nicht die erwartete Form
	 * {@code <...>/Distant_Horizons_server_data/<Server>/<Dimension>} hat.
	 */
	static File mitKennung(File aktuell, long seedHash) {
		return mitKennung(aktuell, kennung(seedHash));
	}

	/**
	 * Wie {@link #mitKennung(File, long)} mit fertiger Kennung (Seed-Hash-Hex oder {@code w-<Hex>} einer Welt-ID).
	 * Eine Kennung, die nicht pfadsicher ist (siehe {@link WeltIdKennung#pfadsicher}), ergibt {@code null}.
	 */
	static File mitKennung(File aktuell, String kennung) {
		if (aktuell == null || !WeltIdKennung.pfadsicher(kennung)) {
			return null;
		}
		File dimension = new File(aktuell.getPath()); // normalisierte Kopie, keine Platte
		String dimName = dimension.getName();
		File server = dimension.getParentFile();
		if (dimName.isEmpty() || server == null || server.getName().isEmpty()) {
			return null;
		}
		File daten = server.getParentFile();
		if (daten == null || !DATEN_ORDNER.equals(daten.getName())) {
			return null;
		}
		return new File(new File(daten, server.getName() + "@" + kennung), dimName);
	}
}
