package de.wanderwelt.lodsync;

import net.fabricmc.api.ClientModInitializer;
import net.fabricmc.loader.api.FabricLoader;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

/**
 * Einstieg der Client-Mod. Ohne Distant Horizons (oder ohne Quelle in der Konfiguration) tut die
 * Mod nichts; alles, was DH-Klassen braucht, steckt in {@link Betrieb} und wird nur dann geladen.
 */
public final class LodSyncClient implements ClientModInitializer {
	public static final String MOD_ID = "wanderwelt-lodsync";
	public static final Logger LOGGER = LoggerFactory.getLogger("wanderwelt-lodsync");

	@Override
	public void onInitializeClient() {
		if (!FabricLoader.getInstance().isModLoaded("distanthorizons")) {
			LOGGER.info("[lodsync] Distant Horizons nicht installiert, die Mod tut nichts.");
			return;
		}
		// Ordner je Welt: unabhaengig von der Quelle, so frueh wie moeglich (vor dem ersten Level-Load)
		OrdnerHaken.installieren(Config.laden(FabricLoader.getInstance().getConfigDir().resolve("wanderwelt-lodsync.json")));
		Betrieb.start(FabricLoader.getInstance().getConfigDir(), FabricLoader.getInstance().getGameDir());
	}
}
