package de.wanderwelt.chatverlauf;

import net.minecraft.network.codec.ByteBufCodecs;
import net.minecraft.network.codec.StreamCodec;
import net.minecraft.network.FriendlyByteBuf;
import net.minecraft.network.protocol.common.custom.CustomPacketPayload;
import net.minecraft.resources.Identifier;

/**
 * Die Nachricht {@code wanderwelt:weltid} (Server an Client, Konfigurationsphase): die Wanderwelt-Welt-ID als
 * ein String. Das ist alles; keine Personen- oder Verbindungsdaten. Fabric sendet sie nur an Clients, die den
 * Kanal angemeldet haben (Fabric-Clients mit der Client-Mod lodsync); Vanilla-Clients merken nichts.
 */
record WeltIdPayload(String id) implements CustomPacketPayload {
	static final Identifier KENNUNG = Identifier.fromNamespaceAndPath("wanderwelt", "weltid");
	static final Type<WeltIdPayload> TYPE = new Type<>(KENNUNG);
	/**
	 * Obergrenze beim Lesen (bewusst großzügig, damit ein längerer String den Empfänger nicht mit einem
	 * Dekodierfehler trennt); gesendet wird nur eine geprüfte ID ({@link WeltId#MAX} Zeichen).
	 */
	static final int LESE_GRENZE = 256;
	static final StreamCodec<FriendlyByteBuf, WeltIdPayload> CODEC =
			StreamCodec.composite(ByteBufCodecs.stringUtf8(LESE_GRENZE), WeltIdPayload::id, WeltIdPayload::new);

	@Override
	public Type<? extends CustomPacketPayload> type() {
		return TYPE;
	}
}
