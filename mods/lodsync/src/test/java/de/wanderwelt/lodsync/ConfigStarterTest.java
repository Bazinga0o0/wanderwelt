package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

class ConfigStarterTest {
	@TempDir
	Path tmp;

	private Config laden(String json) throws IOException {
		Path f = tmp.resolve("c.json");
		Files.writeString(f, json);
		return Config.laden(f);
	}

	@Test
	void starterTypIstAktivOhneUrlUndToken() throws IOException {
		Config c = laden("{\"quelle_typ\":\"starter\"}");
		assertTrue(c.istStarter());
		assertFalse(c.istHttp());
		assertTrue(c.aktiv());
		assertNull(c.problem());
		assertEquals("starter lodsync-starter.json", c.beschreibung());
	}

	@Test
	void ohneKonfigurationGiltDerStarterAlsQuelle() throws IOException {
		Config ohneDatei = Config.laden(tmp.resolve("gibt-es-nicht.json"));
		assertTrue(ohneDatei.istStarter());
		assertTrue(ohneDatei.aktiv());
		assertTrue(laden("{}").istStarter());
		assertTrue(laden("{\"drosselung_ms\":20,\"ordner_je_welt\":true}").istStarter(), "nur Nebenwerte: Quelle bleibt der Starter");
		assertTrue(laden("{\"adressen\":[\"mc.example.org\"]}").istStarter());
	}

	@Test
	void bestehendeQuellenAngabenBleibenGueltig() throws IOException {
		assertTrue(laden("{\"quelle\":\"x\"}").aktiv());
		assertFalse(laden("{\"quelle\":\"x\"}").istStarter());
		assertTrue(laden("{\"url\":\"http://a\"}").istHttp());
		assertFalse(laden("{\"quelle_typ\":\"ordner\"}").aktiv(), "ausdruecklich ordner ohne quelle ruht weiter");
	}

	@Test
	void typWirdOhneGrossKleinUndLeerzeichenErkannt() throws IOException {
		assertTrue(laden("{\"quelle_typ\":\" Starter \"}").istStarter());
	}

	@Test
	void urlUndTokenDerConfigGeltenFuerStarterNicht() throws IOException {
		Config c = laden("{\"quelle_typ\":\"starter\",\"url\":\"https://x.example\",\"token\":\"geheim\"}");
		assertTrue(c.istStarter());
		assertFalse(c.beschreibung().contains("x.example"));
		assertFalse(c.beschreibung().contains("geheim"));
		assertFalse(c.toString().contains("geheim"));
	}

	@Test
	void dateiOrtKannUeberschriebenWerden() throws IOException {
		String pfad = tmp.resolve("x.json").toString().replace("\\", "\\\\");
		Config c = laden("{\"quelle_typ\":\"starter\",\"starter_datei\":\"  " + pfad + " \"}");
		assertEquals(tmp.resolve("x.json"), c.starterDateiPfad());
		// Ohne Angabe: der Standardort des Starters
		Config d = laden("{\"quelle_typ\":\"starter\"}");
		assertEquals("lodsync-starter.json", d.starterDateiPfad().getFileName().toString());
	}

	@Test
	void bisherigeTypenBleibenUnveraendert() throws IOException {
		assertTrue(laden("{\"quelle_typ\":\"http\",\"url\":\"http://127.0.0.1:1\",\"token\":\"t\"}").istHttp());
		assertTrue(laden("{\"quelle\":\"x\"}").aktiv());
		assertFalse(laden("{\"quelle_typ\":\"ordner\"}").aktiv());
		assertFalse(laden("{\"quelle_typ\":\"unbekannt\"}").aktiv());
		assertTrue(laden("{\"quelle_typ\":\"unbekannt\"}").problem().contains("starter"));
		assertFalse(laden("{\"quelle_typ\":\"unbekannt\"}").istStarter());
		// Alte Konfiguration ohne Typ: nur url -> http, quelle -> ordner (kein Starter); ganz ohne Angabe: Starter
		assertFalse(laden("{\"url\":\"http://127.0.0.1:1\"}").istStarter());
		assertFalse(laden("{\"quelle\":\"x\"}").istStarter());
		assertTrue(laden("{}").istStarter());
	}
}
