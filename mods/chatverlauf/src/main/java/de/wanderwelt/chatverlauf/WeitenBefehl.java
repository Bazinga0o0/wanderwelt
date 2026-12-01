package de.wanderwelt.chatverlauf;

import com.mojang.brigadier.CommandDispatcher;
import com.mojang.brigadier.arguments.IntegerArgumentType;
import com.mojang.brigadier.builder.LiteralArgumentBuilder;
import com.mojang.brigadier.builder.RequiredArgumentBuilder;

import java.util.function.BiConsumer;
import java.util.function.Predicate;

/**
 * Befehl {@code /wanderwelt weiten <sicht> <simulation>}: ändert Sicht- und Simulationsweite des
 * laufenden Servers. Der Starter schickt ihn über RCON, wenn der Host die Weiten im Spiel ändert.
 *
 * <p>Der Baum ist unabhängig von Minecraft-Klassen (Quelle {@code S}), damit er ohne laufenden
 * Server testbar ist; die Anbindung an den Server steht in {@link ChatVerlauf}.
 *
 * <p>Antwort bei Erfolg, fest und maschinenlesbar (der Starter prüft sie):
 * {@code Sichtweite <n>, Simulationsweite <m>} – die Werte, die der Server danach tatsächlich hat.
 */
public final class WeitenBefehl {
	/** Grenzen der Mod, gleich denen des Starters (Leistungsprofil). */
	public static final int MIN = 3;
	public static final int MAX = 32;

	private WeitenBefehl() {
	}

	/** Setzt die Weiten und liefert die danach tatsächlich geltenden Werte {sicht, simulation}. */
	public interface Setzer<S> {
		int[] setze(S quelle, int sicht, int simulation);
	}

	/** Die feste Antwort des Befehls. */
	public static String antwort(int sicht, int simulation) {
		return "Sichtweite " + sicht + ", Simulationsweite " + simulation;
	}

	/**
	 * Baut den Befehlsbaum.
	 *
	 * @param erlaubt   wer den Befehl sehen und ausführen darf (Konsole, Stufe 4)
	 * @param setzer    wendet die Weiten an
	 * @param antworter gibt die Antwort an die Quelle aus
	 */
	public static <S> LiteralArgumentBuilder<S> baum(Predicate<S> erlaubt, Setzer<S> setzer,
			BiConsumer<S, String> antworter) {
		RequiredArgumentBuilder<S, Integer> simulation = RequiredArgumentBuilder
				.<S, Integer>argument("simulation", IntegerArgumentType.integer(MIN, MAX))
				.executes(ctx -> {
					int[] ist = setzer.setze(ctx.getSource(),
							IntegerArgumentType.getInteger(ctx, "sicht"),
							IntegerArgumentType.getInteger(ctx, "simulation"));
					antworter.accept(ctx.getSource(), antwort(ist[0], ist[1]));
					return 1;
				});
		return LiteralArgumentBuilder.<S>literal("wanderwelt")
				.requires(erlaubt)
				.then(LiteralArgumentBuilder.<S>literal("weiten")
						.then(RequiredArgumentBuilder.<S, Integer>argument("sicht", IntegerArgumentType.integer(MIN, MAX))
								.then(simulation)));
	}

	public static <S> void registriere(CommandDispatcher<S> d, Predicate<S> erlaubt, Setzer<S> setzer,
			BiConsumer<S, String> antworter) {
		d.register(baum(erlaubt, setzer, antworter));
	}
}
