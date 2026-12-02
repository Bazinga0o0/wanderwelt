package de.wanderwelt.lodsync;

import com.mojang.brigadier.arguments.StringArgumentType;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.function.Consumer;
import net.fabricmc.fabric.api.client.command.v2.ClientCommandRegistrationCallback;
import net.fabricmc.fabric.api.client.command.v2.ClientCommands;
import net.fabricmc.fabric.api.client.event.lifecycle.v1.ClientChunkEvents;
import net.fabricmc.fabric.api.client.event.lifecycle.v1.ClientTickEvents;
import net.fabricmc.fabric.api.client.networking.v1.ClientPlayConnectionEvents;
import net.minecraft.SharedConstants;
import net.minecraft.client.Minecraft;
import net.minecraft.network.chat.Component;
import net.minecraft.world.level.ChunkPos;

/**
 * Verdrahtung, wenn Distant Horizons da ist: DH-Ereignisse, Fabric-Ereignisse (Live-Chunks),
 * Autostart, Befehl {@code /lodsync} und (nur im Test) eine Fernsteuerung ueber eine Textdatei.
 */
final class Betrieb {
	private static Config config;
	private static final Vorrang VORRANG = new Vorrang();
	private static final DhBruecke DH = new DhBruecke();
	private static Einspeiser einspeiser;

	/** Bewegung (Chunks, Chebyshev) seit dem letzten Lauf, die einen neuen Abgleich ausloest: halbe Region. */
	private static final int BEREICH_CHUNKS = 16;
	/** Mindestabstand zwischen zwei Laeufen (ms), auch bei Bewegung oder Folgelauf. */
	private static final long MIN_ABSTAND_MS = 15_000L;

	private static int ticksSeitBeitritt;
	private static boolean autoGestartet;
	private static long letzterStartMs;
	private static int[] letzteMitte = {0, 0};
	private static final boolean KEIN_AUTOSTART = Boolean.getBoolean("lodsync.keinAutostart");
	private static volatile List<int[]> probeSatz = new ArrayList<>();
	private static final java.util.concurrent.ExecutorService PROBE_POOL = java.util.concurrent.Executors.newSingleThreadExecutor(r -> {
		Thread th = new Thread(r, "lodsync-probe");
		th.setDaemon(true);
		return th;
	});

	private Betrieb() {
	}

	static void start(Path configDir, Path gameDir) {
		config = Config.laden(configDir.resolve("wanderwelt-lodsync.json"));
		if (!config.aktiv()) {
			LodSyncClient.LOGGER.info("[lodsync] {}, die Mod tut nichts.", config.problem());
			return;
		}
		ChunkQuelle quelle = quelleBauen(config);
		LodSyncClient.LOGGER.info("[lodsync] Quelle={} drosselung_ms={} max_chunks={} intervall_s={} autostart={}",
			config.beschreibung(), config.drosselungMs, config.maxChunks, config.intervallS, !KEIN_AUTOSTART);
		if (config.istHttp() && config.token.isEmpty()) {
			LodSyncClient.LOGGER.warn("[lodsync] kein token in wanderwelt-lodsync.json, der Dienst wird die Anfragen vermutlich ablehnen");
		}
		if (!DH.registrieren()) {
			LodSyncClient.LOGGER.warn("[lodsync] DH-Anmeldung unvollstaendig");
		}
		einspeiser = new Einspeiser(config, quelle, VORRANG, DH);

		ClientChunkEvents.CHUNK_LOAD.register((level, chunk) ->
			VORRANG.liveGeladen(chunk.getPos().x(), chunk.getPos().z(), jetzt()));
		ClientChunkEvents.CHUNK_UNLOAD.register((level, chunk) ->
			VORRANG.liveEntladen(chunk.getPos().x(), chunk.getPos().z(), jetzt()));
		ClientPlayConnectionEvents.JOIN.register((handler, sender, client) -> {
			VORRANG.zuruecksetzen();
			einspeiser.quelle().zuruecksetzen();
			ticksSeitBeitritt = 0;
			autoGestartet = false;
		});
		// Welt verlassen: einen laufenden Abgleich beenden (bricht den Download ab, verwirft die Puffer, Faeden enden)
		ClientPlayConnectionEvents.DISCONNECT.register((handler, client) -> einspeiser.stoppen());
		ClientTickEvents.END_CLIENT_TICK.register(Betrieb::tick);

		ClientCommandRegistrationCallback.EVENT.register((dispatcher, context) ->
			dispatcher.register(ClientCommands.literal("lodsync")
				.executes(c -> {
					befehl("status", c.getSource()::sendFeedback);
					return 1;
				})
				.then(ClientCommands.argument("args", StringArgumentType.greedyString())
					.executes(c -> {
						befehl(StringArgumentType.getString(c, "args"), c.getSource()::sendFeedback);
						return 1;
					}))));

		if (Boolean.getBoolean("lodsync.fernsteuerung")) {
			fernsteuerungStarten(gameDir.resolve("lodsync-befehl.txt"));
		}
	}

	private static ChunkQuelle quelleBauen(Config c) {
		if (c.istHttp()) {
			int dataVersion = SharedConstants.getCurrentVersion().dataVersion().version();
			return new HttpQuelle(c.basisUri(), c.token, dataVersion, HttpEinstellungen.standard());
		}
		if (c.istStarter()) {
			int dataVersion = SharedConstants.getCurrentVersion().dataVersion().version();
			return new StarterQuelle(c.starterDateiPfad(), Betrieb::serverAdresse, dataVersion, HttpEinstellungen.standard());
		}
		return new OrdnerQuelle(Path.of(c.quelle));
	}

	/** Adresse des Servers, mit dem der Spieler verbunden ist (wie im Servereintrag); {@code null}: keine Verbindung. */
	private static String serverAdresse() {
		net.minecraft.client.multiplayer.ServerData s = Minecraft.getInstance().getCurrentServer();
		return s == null ? null : s.ip;
	}

	private static long jetzt() {
		return System.currentTimeMillis() / 1000L;
	}

	private static void tick(Minecraft mc) {
		if (mc.player == null || mc.level == null) {
			return;
		}
		ticksSeitBeitritt++;
		if (KEIN_AUTOSTART || !DH.bereit()) {
			return;
		}
		if (!autoGestartet) {
			if (ticksSeitBeitritt >= 200) {
				autoGestartet = true;
				LodSyncClient.LOGGER.info("[lodsync] Autostart");
				befehl("scan", null);
			}
			return;
		}
		if (ticksSeitBeitritt % 20 != 0 || einspeiser.laeuft()) {
			return;
		}
		// Wiederholte Abgleiche: nach Ablauf des Intervalls, nach einer halben Region Bewegung
		// oder als Folgelauf, wenn der letzte Lauf an max_chunks gestossen ist.
		long vergangen = System.currentTimeMillis() - letzterStartMs;
		String grund = null;
		if (vergangen >= MIN_ABSTAND_MS) {
			int[] m = spielerChunk();
			if (einspeiser.folgelaufNoetig()) {
				grund = "Folgelauf (max_chunks erreicht)";
			} else if (Math.max(Math.abs(m[0] - letzteMitte[0]), Math.abs(m[1] - letzteMitte[1])) >= BEREICH_CHUNKS) {
				grund = "neuer Bereich (" + m[0] + "," + m[1] + ")";
			} else if (config.intervallS > 0 && vergangen >= config.intervallS * 1000L) {
				grund = "Intervall " + config.intervallS + " s";
			}
		}
		if (grund != null) {
			LodSyncClient.LOGGER.info("[lodsync] erneuter Abgleich: {}", grund);
			befehl("scan", null);
		}
	}


	private static void ausgeben(String text, Consumer<Component> chat) {
		LodSyncClient.LOGGER.info("[lodsync] {}", text);
		if (chat != null) {
			Minecraft.getInstance().execute(() -> chat.accept(Component.literal("[lodsync] " + text)));
		}
	}

	private static int[] spielerChunk() {
		Minecraft mc = Minecraft.getInstance();
		if (mc.player == null) {
			return new int[] {0, 0};
		}
		ChunkPos p = mc.player.chunkPosition();
		return new int[] {p.x(), p.z()};
	}

	/** Fuehrt eine Zeile des Befehls aus (Haupt-Thread). */
	static void befehl(String zeile, Consumer<Component> chat) {
		String[] t = zeile.trim().split("\\s+");
		String kopf = t.length == 0 ? "status" : t[0];
		switch (kopf) {
			case "scan" -> {
				Consumer<String> aus = s -> ausgeben(s, null);
				if (einspeiser.laeuft()) {
					ausgeben("ein Lauf laeuft schon", chat);
				} else {
					if (t.length > 1 && t[1].equals("voll")) {
						einspeiser.quelle().zuruecksetzen();
						ausgeben("Merkstand der Quelle verworfen, alles wird neu geholt", chat);
					}
					letzterStartMs = System.currentTimeMillis();
					letzteMitte = spielerChunk();
					if (einspeiser.starten(Betrieb::spielerChunk, aus)) {
						ausgeben("Lauf gestartet", chat);
					}
				}
			}
			case "stop" -> {
				einspeiser.stoppen();
				ausgeben("Stopp angefordert", chat);
			}
			case "status" -> ausgeben("DH bereit=" + DH.bereit() + ", Lauf aktiv=" + einspeiser.laeuft()
				+ ", DH verarbeitet=" + DH.verarbeitet() + ", letzter Bericht: " + einspeiser.bericht(), chat);
			case "probe" -> probe(t, chat);
			default -> ausgeben("unbekannt: " + zeile + " (scan [voll], stop, status, probe wahl [n] | probe <name> | probe <name> x z)", chat);
		}
	}

	/**
	 * Test-Hilfe: gibt fuer eine Auswahl ferner Chunkpositionen die LOD-Daten aus.
	 * {@code probe wahl [n]} waehlt n Chunks der Quelle ausserhalb der Sichtweite und merkt sie;
	 * {@code probe <name>} gibt sie unter diesem Namen (z. B. vorher/nachher) aus;
	 * {@code probe <name> x z} gibt einen einzelnen Chunk aus.
	 */
	private static void probe(String[] t, Consumer<Component> chat) {
		if (t.length < 2) {
			ausgeben("probe wahl [n] | probe <name> | probe <name> x z", chat);
			return;
		}
		// DH-Lesezugriffe blockieren und duerfen nicht auf dem Render-Thread laufen (haengt sonst)
		final int rd = Minecraft.getInstance().options.getEffectiveRenderDistance();
		final int[] m = spielerChunk();
		PROBE_POOL.execute(() -> {
			try {
				probeAusfuehren(t, chat, rd, m);
			} catch (RuntimeException e) {
				LodSyncClient.LOGGER.error("[lodsync] probe fehlgeschlagen", e);
			}
		});
	}

	private static void probeAusfuehren(String[] t, Consumer<Component> chat, int rd, int[] m) {
		if (t[1].equals("wahl")) {
			int n = t.length > 2 ? Integer.parseInt(t[2]) : 6;
			if (config.quelle.isBlank()) {
				ausgeben("probe wahl braucht 'quelle' (lokaler Ordner mit Region-Dateien, nur fuer Tests) in der Konfiguration", chat);
				return;
			}
			try {
				QuellIndex idx = QuellIndex.lesen(Path.of(config.quelle), null);
				List<QuellIndex.Eintrag> fern = new ArrayList<>();
				for (QuellIndex.Eintrag e : idx.eintraege) {
					if (Math.max(Math.abs(e.chunkX() - m[0]), Math.abs(e.chunkZ() - m[1])) > rd + 2) {
						fern.add(e);
					}
				}
				fern.sort((a, b) -> a.chunkX() != b.chunkX() ? Integer.compare(a.chunkX(), b.chunkX()) : Integer.compare(a.chunkZ(), b.chunkZ()));
				List<int[]> satz = new ArrayList<>();
				// gleichmaessig verteilt, aber nur Chunks, die wirklich fertig (Status full) sind
				for (int i = 0; i < n && !fern.isEmpty(); i++) {
					int start = (int) ((long) i * fern.size() / n);
					for (int k = 0; k < fern.size(); k++) {
						QuellIndex.Eintrag e = fern.get((start + k) % fern.size());
						if (ChunkUmwandler.istFertig(e) && satz.stream().noneMatch(p -> p[0] == e.chunkX() && p[1] == e.chunkZ())) {
							satz.add(new int[] {e.chunkX(), e.chunkZ()});
							break;
						}
					}
				}
				probeSatz = satz;
				StringBuilder sb = new StringBuilder("Probesatz (" + satz.size() + " aus " + fern.size() + " fernen Chunks, Sichtweite " + rd + "):");
				for (int[] p : satz) {
					sb.append(" (").append(p[0]).append(',').append(p[1]).append(')');
				}
				ausgeben(sb.toString(), chat);
			} catch (IOException | NumberFormatException e) {
				ausgeben("probe wahl fehlgeschlagen: " + e, chat);
			}
			return;
		}
		String name = t[1];
		List<int[]> satz = probeSatz;
		if (t.length >= 4) {
			satz = List.of(new int[] {Integer.parseInt(t[2]), Integer.parseInt(t[3])});
		}
		for (int[] p : satz) {
			ausgeben("PROBE[" + name + "] chunk " + p[0] + "," + p[1] + ": " + DH.probe(p[0], p[1]), chat);
		}
	}

	private static void fernsteuerungStarten(Path datei) {
		Thread t = new Thread(() -> {
			while (true) {
				try {
					Thread.sleep(500);
					if (Files.isRegularFile(datei)) {
						List<String> zeilen = Files.readAllLines(datei, StandardCharsets.UTF_8);
						Files.deleteIfExists(datei);
						for (String z : zeilen) {
							if (z.isBlank() || z.startsWith("#")) {
								continue;
							}
							Minecraft.getInstance().execute(() -> {
								try {
									befehl(z, null);
								} catch (RuntimeException e) {
									LodSyncClient.LOGGER.error("[lodsync] Befehl fehlgeschlagen: " + z, e);
								}
							});
						}
					}
				} catch (InterruptedException e) {
					return;
				} catch (IOException | RuntimeException e) {
					LodSyncClient.LOGGER.warn("[lodsync] Fernsteuerung: {}", e.toString());
				}
			}
		}, "lodsync-fernsteuerung");
		t.setDaemon(true);
		t.start();
		LodSyncClient.LOGGER.info("[lodsync] Fernsteuerung ueber {}", datei);
	}
}
