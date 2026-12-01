package de.wanderwelt.chatverlauf;

import com.mojang.brigadier.CommandDispatcher;
import com.mojang.brigadier.exceptions.CommandSyntaxException;
import org.junit.jupiter.api.Test;

import java.util.ArrayList;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class WeitenBefehlTest {
	/** Quelle im Test: nur die Berechtigung zählt. */
	record Quelle(boolean stufe4) {
	}

	private final List<String> aufrufe = new ArrayList<>();
	private final List<String> antworten = new ArrayList<>();
	private final CommandDispatcher<Quelle> d = new CommandDispatcher<>();

	WeitenBefehlTest() {
		WeitenBefehl.registriere(d, Quelle::stufe4, (q, sicht, sim) -> {
			aufrufe.add(sicht + "/" + sim);
			return new int[] {sicht, sim};
		}, (q, text) -> antworten.add(text));
	}

	@Test
	void gueltigeWerteWerdenGesetztUndFestFormatiertBeantwortet() throws CommandSyntaxException {
		d.execute("wanderwelt weiten 12 10", new Quelle(true));
		assertEquals(List.of("12/10"), aufrufe);
		assertEquals(List.of("Sichtweite 12, Simulationsweite 10"), antworten);
	}

	@Test
	void grenzenGelten() throws CommandSyntaxException {
		d.execute("wanderwelt weiten 3 32", new Quelle(true));
		d.execute("wanderwelt weiten 32 3", new Quelle(true));
		assertEquals(List.of("3/32", "32/3"), aufrufe);
		for (String falsch : List.of("2 10", "10 2", "1 10", "10 1", "33 10", "10 33", "0 0", "-5 10", "10 -5")) {
			assertThrows(CommandSyntaxException.class, () -> d.execute("wanderwelt weiten " + falsch, new Quelle(true)), falsch);
		}
		assertEquals(2, aufrufe.size(), "ungültige Werte dürfen nichts setzen");
	}

	@Test
	void keineZahlOderFehlendeArgumenteSindFehler() {
		for (String falsch : List.of("wanderwelt weiten", "wanderwelt weiten 10", "wanderwelt weiten a b",
				"wanderwelt weiten 10.5 10", "wanderwelt weiten 10 10 10", "wanderwelt")) {
			assertThrows(CommandSyntaxException.class, () -> d.execute(falsch, new Quelle(true)), falsch);
		}
		assertTrue(aufrufe.isEmpty());
	}

	@Test
	void ohneStufe4WirdNichtsAusgefuehrt() {
		assertThrows(CommandSyntaxException.class, () -> d.execute("wanderwelt weiten 10 10", new Quelle(false)));
		assertTrue(aufrufe.isEmpty());
		assertTrue(antworten.isEmpty());
	}

	@Test
	void antwortNenntDieTatsaechlichGesetztenWerte() throws CommandSyntaxException {
		CommandDispatcher<Quelle> e = new CommandDispatcher<>();
		WeitenBefehl.registriere(e, Quelle::stufe4, (q, sicht, sim) -> new int[] {sicht - 1, sim + 1},
				(q, text) -> antworten.add(text));
		e.execute("wanderwelt weiten 10 10", new Quelle(true));
		assertEquals(List.of("Sichtweite 9, Simulationsweite 11"), antworten);
	}
}
