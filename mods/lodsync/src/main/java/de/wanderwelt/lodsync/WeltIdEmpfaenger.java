package de.wanderwelt.lodsync;

import net.fabricmc.fabric.api.client.networking.v1.ClientConfigurationConnectionEvents;
import net.fabricmc.fabric.api.client.networking.v1.ClientConfigurationNetworking;
import net.fabricmc.fabric.api.client.networking.v1.ClientPlayConnectionEvents;
import net.fabricmc.fabric.api.networking.v1.PayloadTypeRegistry;
import net.minecraft.network.FriendlyByteBuf;
import net.minecraft.network.codec.ByteBufCodecs;
import net.minecraft.network.codec.StreamCodec;
import net.minecraft.network.protocol.common.custom.CustomPacketPayload;
import net.minecraft.resources.Identifier;

/**
 * Empfaenger der Wanderwelt-Welt-ID: die Nachricht {@code wanderwelt:weltid} (Server an Client, Konfigurationsphase,
 * ein String; Gegenstueck zu {@code WeltIdPayload} der Server-Mod chatverlauf ab 1.3.0). Fabric meldet dem Server
 * den Kanal beim Verbindungsaufbau an; nur dann schickt ein Wanderwelt-Server die ID. Server ohne die Mod senden
 * nichts, und der Client merkt keinen Unterschied. Die Konfigurationsphase liegt vor dem Betreten der Welt, die ID ist
 * also da, bevor Distant Horizons das erste Level laedt und den Ordner-Hook fragt.
 *
 * <p>Die ID bleibt nur im Speicher ({@link WeltIdSpeicher}) und wird beim Start der naechsten Konfiguration und beim
 * Trennen verworfen. Eine ungueltige ID wird ignoriert (zaehlt als keine).
 */
final class WeltIdEmpfaenger {
	static final Identifier KENNUNG = Identifier.fromNamespaceAndPath("wanderwelt", "weltid");
	static final CustomPacketPayload.Type<Nachricht> TYPE = new CustomPacketPayload.Type<>(KENNUNG);
	/** Lesegrenze, bewusst weiter als {@link WeltIdKennung#MAX}: ein laengerer String soll nicht zum Dekodierfehler werden. */
	static final int LESE_GRENZE = 256;
	static final StreamCodec<FriendlyByteBuf, Nachricht> CODEC =
		StreamCodec.composite(ByteBufCodecs.stringUtf8(LESE_GRENZE), Nachricht::id, Nachricht::new);

	/** Der Inhalt der Nachricht: nur die ID. */
	record Nachricht(String id) implements CustomPacketPayload {
		@Override
		public Type<? extends CustomPacketPayload> type() {
			return TYPE;
		}
	}

	private WeltIdEmpfaenger() {
	}

	/** Meldet Kanal und Empfaenger bei Fabric an. Einmal beim Modstart (vor der ersten Verbindung). */
	static void registrieren() {
		PayloadTypeRegistry.clientboundConfiguration().register(TYPE, CODEC);
		ClientConfigurationNetworking.registerGlobalReceiver(TYPE, (nachricht, kontext) -> empfangen(nachricht.id()));
		// Eine neue Verbindung (oder Neukonfiguration) beginnt ohne ID; Trennen verwirft sie ebenfalls.
		ClientConfigurationConnectionEvents.INIT.register((handler, client) -> WeltIdSpeicher.verwerfen());
		ClientConfigurationConnectionEvents.DISCONNECT.register((handler, client) -> WeltIdSpeicher.verwerfen());
		ClientPlayConnectionEvents.DISCONNECT.register((handler, client) -> WeltIdSpeicher.verwerfen());
		LodSyncClient.LOGGER.info("[lodsync] Welt-ID: Kanal {} angemeldet (Empfang in der Konfigurationsphase)", KENNUNG);
	}

	static void empfangen(String roh) {
		if (WeltIdSpeicher.setzen(roh)) {
			LodSyncClient.LOGGER.info("[lodsync] Welt-ID empfangen (Konfigurationsphase), Ordner-Kennung {}",
				WeltIdKennung.kurz(WeltIdKennung.kennung(roh)));
		} else {
			LodSyncClient.LOGGER.warn("[lodsync] Welt-ID vom Server hat kein gueltiges Format und wird ignoriert (Laenge {})",
				roh == null ? -1 : roh.length());
		}
	}
}
