package de.wanderwelt.lodsync;

import com.seibel.distanthorizons.api.DhApi;
import com.seibel.distanthorizons.api.enums.worldGeneration.EDhApiLevelType;
import com.seibel.distanthorizons.api.interfaces.override.levelHandling.IDhApiSaveStructure;
import com.seibel.distanthorizons.api.interfaces.world.IDhApiLevelWrapper;
import com.seibel.distanthorizons.api.methods.events.DhApiEventRegister;
import com.seibel.distanthorizons.api.methods.events.abstractEvents.DhApiAfterDhInitEvent;
import com.seibel.distanthorizons.api.methods.events.sharedParameterObjects.DhApiEventParam;
import java.io.File;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import net.minecraft.client.Minecraft;
import net.minecraft.client.multiplayer.ServerData;

/**
 * Haengt sich in DHs offiziellen Hook {@link IDhApiSaveStructure} ein und liefert je Welt einen eigenen
 * Ordner (siehe {@link WeltOrdner}). Wirksam nur fuer Mehrspieler-Client-Level (nicht Einzelspieler, nicht Replay);
 * sonst {@code null} (DH-Standard). Der Hook legt selbst nichts an, den Ordner erzeugt DH.
 * Diese Klasse braucht DH-Klassen und wird nur geladen, wenn DH installiert ist.
 */
final class OrdnerHaken implements IDhApiSaveStructure {
	/** Hoeher als der Standard (10), damit wir nicht stillschweigend von einem Standard-Override ersetzt werden. */
	static final int PRIORITAET = 20;

	private final Config config;
	private final IDhApiSaveStructure vorgaenger;
	private final Set<String> geloggt = ConcurrentHashMap.newKeySet();

	private OrdnerHaken(Config config, IDhApiSaveStructure vorgaenger) {
		this.config = config;
		this.vorgaenger = vorgaenger;
	}

	/**
	 * Bindet den Hook bei DH an. Gedacht fuer den Modstart: die Bindung steht dann lange vor dem ersten Level-Load
	 * (DH fragt {@code DhApi.overrides} erst beim Laden eines Levels ab). Zusaetzlich prueft ein
	 * {@link DhApiAfterDhInitEvent}, dass die Bindung nach DHs Start noch gilt.
	 */
	static void installieren(Config config) {
		if (!config.ordnerJeWelt) {
			LodSyncClient.LOGGER.info("[lodsync] Ordner je Welt: aus (ordner_je_welt=false), DH-Standardordner bleiben.");
			return;
		}
		for (String a : config.adressen) {
			if (AdressFilter.lesen(a) == null) {
				LodSyncClient.LOGGER.warn("[lodsync] adressen: Eintrag '{}' ist keine Adresse (host oder host:port) und trifft nie zu", a);
			}
		}
		// Welt-ID des Wanderwelt-Servers entgegennehmen (nur mit ordner_je_welt: sonst meldet der Client den Kanal gar nicht an)
		WeltIdEmpfaenger.registrieren();
		IDhApiSaveStructure vorher = DhApi.overrides.get(IDhApiSaveStructure.class);
		OrdnerHaken haken = new OrdnerHaken(config, vorher);
		try {
			DhApi.overrides.bind(IDhApiSaveStructure.class, haken);
		} catch (RuntimeException e) {
			LodSyncClient.LOGGER.warn("[lodsync] Ordner je Welt: Anbindung an DH abgelehnt: {}", e.toString());
			return;
		}
		LodSyncClient.LOGGER.info("[lodsync] Ordner je Welt: IDhApiSaveStructure angebunden (Prioritaet {}, Adressen: {}{})",
			PRIORITAET, config.adressen.isEmpty() ? "alle Mehrspieler-Server" : config.adressen,
			vorher != null ? ", bestehender Override wird vorgeschaltet" : "");
		DhApiEventRegister.on(DhApiAfterDhInitEvent.class, new DhApiAfterDhInitEvent() {
			@Override
			public void afterDistantHorizonsInit(DhApiEventParam<Void> input) {
				boolean gilt = DhApi.overrides.get(IDhApiSaveStructure.class) == haken;
				LodSyncClient.LOGGER.info("[lodsync] Ordner je Welt: nach DH-Start {}",
					gilt ? "gebunden (hoechste Prioritaet)" : "NICHT mehr die wirksame Bindung (anderer Override mit hoeherer Prioritaet)");
			}
		});
	}

	@Override
	public int getPriority() {
		return PRIORITAET;
	}

	@Override
	public File overrideFilePath(File currentFilePath, IDhApiLevelWrapper levelWrapper) {
		File vor = null;
		try {
			if (vorgaenger != null) {
				vor = vorgaenger.overrideFilePath(currentFilePath, levelWrapper);
			}
			File basis = vor != null ? vor : currentFilePath;
			File neu = berechnen(basis, levelWrapper);
			return neu != null ? neu : vor;
		} catch (Throwable t) { // DH darf wegen uns nie am Laden eines Levels scheitern
			einmal("fehler:" + t.getClass().getName(), "Fehler im Ordner-Hook, DH-Standard: " + t);
			return vor;
		}
	}

	private File berechnen(File basis, IDhApiLevelWrapper level) {
		if (level.getLevelType() != EDhApiLevelType.CLIENT_LEVEL) {
			einmal("typ", "Level-Typ " + level.getLevelType() + " (kein Mehrspieler-Client-Level), DH-Standard");
			return null;
		}
		ServerData server = Minecraft.getInstance().getCurrentServer();
		if (server == null) {
			einmal("server", "keine Server-Verbindung (Einzelspieler oder Replay), DH-Standard");
			return null;
		}
		if (!AdressFilter.passt(config.adressen, server.ip)) {
			einmal("adresse", "Server-Adresse nicht in 'adressen', DH-Standard");
			return null;
		}
		// Welt-ID vom Wanderwelt-Server (Konfigurationsphase, also schon vor dem Level-Load da) hat Vorrang;
		// den Seed-Hash liest die Mod nur als Rueckfall, und nur, wenn ordner_je_welt ausdruecklich in der Datei steht
		// (Standard ohne Datei: nur mit Welt-ID, fremde Server bleiben unangetastet).
		String weltId = WeltIdSpeicher.aktuell();
		Long hash = weltId == null && config.seedRueckfall ? WeltSeed.lesen(level.getWrappedMcObject()) : null;
		OrdnerWahl.Wahl wahl = OrdnerWahl.waehle(weltId, hash);
		if (wahl == null) {
			einmal("seed", config.seedRueckfall ? "weder Welt-ID noch Welt-Seed lesbar, DH-Standard"
				: "keine Welt-ID vom Server (kein Wanderwelt-Server?), DH-Standard");
			return null;
		}
		File neu = WeltOrdner.mitKennung(basis, wahl.kennung());
		if (neu == null) {
			einmal("pfad", "unerwartete Pfadstruktur (kein <...>/" + WeltOrdner.DATEN_ORDNER + "/<Server>/<Dimension>), DH-Standard");
			return null;
		}
		if (wahl.art() == OrdnerWahl.Art.WELT_ID) {
			LodSyncClient.LOGGER.info("[lodsync] Ordner je Welt: {} mit Welt-ID (Konfigurationsphase davor empfangen, Kennung {})",
				level.getDimensionName(), WeltIdKennung.kurz(wahl.kennung()));
		} else {
			LodSyncClient.LOGGER.info("[lodsync] Ordner je Welt: {} mit Welt-Kennung (keine Welt-ID vom Server, Seed-Hash {})",
				level.getDimensionName(), WeltOrdner.kurz(hash));
		}
		return neu;
	}

	/** Jeden Grund nur einmal je Spielstart loggen. */
	private void einmal(String schluessel, String text) {
		if (geloggt.add(schluessel)) {
			LodSyncClient.LOGGER.info("[lodsync] Ordner je Welt: {}", text);
		}
	}
}
