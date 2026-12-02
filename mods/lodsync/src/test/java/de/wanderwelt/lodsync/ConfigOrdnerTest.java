package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

class ConfigOrdnerTest {
	@TempDir
	Path tmp;

	private Config laden(String json) throws IOException {
		Path f = tmp.resolve("c.json");
		Files.writeString(f, json);
		return Config.laden(f);
	}

	@Test
	void standardIstAnNurMitWeltIdUndAlleServer() throws IOException {
		Config c = laden("{}");
		assertTrue(c.ordnerJeWelt);
		assertFalse(c.seedRueckfall, "ohne ausdrueckliche Angabe: kein Seed-Hash-Override");
		assertTrue(c.adressen.isEmpty());
		Config ohneDatei = Config.laden(tmp.resolve("gibt-es-nicht.json"));
		assertTrue(ohneDatei.ordnerJeWelt);
		assertFalse(ohneDatei.seedRueckfall);
		assertTrue(ohneDatei.adressen.isEmpty());
	}

	@Test
	void ausdruecklichTrueBehaeltDenSeedRueckfall() throws IOException {
		assertTrue(laden("{\"ordner_je_welt\":true}").seedRueckfall, "bestehende Konfiguration bleibt gueltig");
		assertFalse(laden("{\"ordner_je_welt\":false}").seedRueckfall);
		assertFalse(laden("{\"ordner_je_welt\":false}").ordnerJeWelt);
		assertFalse(laden("{\"ordner_je_welt\":null}").seedRueckfall);
		assertFalse(laden("kaputt{").seedRueckfall);
		assertTrue(laden("kaputt{").ordnerJeWelt, "kaputte Datei: Standardwerte");
	}

	@Test
	void wirdGelesenUndBereinigt() throws IOException {
		Config c = laden("{\"ordner_je_welt\":false,\"adressen\":[\"  Mc.Example.org \",\"b:1\",null]}");
		assertFalse(c.ordnerJeWelt);
		assertEquals(List.of("Mc.Example.org", "b:1", ""), c.adressen);
	}

	@Test
	void adressenNullWirdLeereListe() throws IOException {
		Config c = laden("{\"adressen\":null}");
		assertTrue(c.adressen.isEmpty());
	}

	@Test
	void unabhaengigVonDerQuelle() throws IOException {
		Config c = laden("{\"ordner_je_welt\":true}");
		assertTrue(c.aktiv(), "keine Quelle angegeben: Standard ist der Starter");
		assertTrue(c.ordnerJeWelt, "der Ordner je Welt gilt trotzdem");
		Config ruht = laden("{\"quelle_typ\":\"ordner\",\"ordner_je_welt\":true}");
		assertFalse(ruht.aktiv(), "ausdruecklich ordner ohne quelle: der Abgleich ruht");
		assertTrue(ruht.ordnerJeWelt, "der Ordner je Welt gilt trotzdem");
	}
}
