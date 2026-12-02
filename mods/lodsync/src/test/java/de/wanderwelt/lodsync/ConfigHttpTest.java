package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

class ConfigHttpTest {
	@TempDir
	Path tmp;

	private Config laden(String json) throws IOException {
		Path f = tmp.resolve("c.json");
		Files.writeString(f, json);
		return Config.laden(f);
	}

	@Test
	void httpKonfigurationWirdGelesen() throws IOException {
		Config c = laden("{\"quelle_typ\":\"http\",\"url\":\"https://koordinator.example:8443\",\"token\":\"geheim123\",\"intervall_s\":120}");
		assertTrue(c.istHttp());
		assertTrue(c.aktiv());
		assertEquals("geheim123", c.token);
		assertEquals(120, c.intervallS);
		assertEquals("koordinator.example", c.basisUri().getHost());
	}

	@Test
	void altesFormatOhneTypBleibtOrdner() throws IOException {
		Config c = laden("{\"quelle\":\"x\"}");
		assertFalse(c.istHttp());
		assertTrue(c.aktiv());
		assertEquals(300, c.intervallS, "Standardintervall");
	}

	@Test
	void nurUrlOhneTypWirdAlsHttpErkannt() throws IOException {
		Config c = laden("{\"url\":\"http://127.0.0.1:1\"}");
		assertTrue(c.istHttp());
		assertTrue(c.aktiv());
	}

	@Test
	void httpOhneGueltigeUrlIstInaktivMitHinweis() throws IOException {
		for (String j : new String[] {
			"{\"quelle_typ\":\"http\"}",
			"{\"quelle_typ\":\"http\",\"url\":\"koordinator\"}",
			"{\"quelle_typ\":\"http\",\"url\":\"ftp://x\"}",
			"{\"quelle_typ\":\"http\",\"url\":\"http://\"}",
			"{\"quelle_typ\":\"http\",\"url\":\"ht tp://x\"}",
		}) {
			Config c = laden(j);
			assertFalse(c.aktiv(), j);
			assertNotNull(c.problem(), j);
		}
		assertNull(laden("{\"quelle_typ\":\"http\",\"url\":\"http://a\"}").problem());
	}

	@Test
	void unbekannterTypIstInaktiv() throws IOException {
		Config c = laden("{\"quelle_typ\":\"ftp\",\"quelle\":\"x\",\"url\":\"http://a\"}");
		assertFalse(c.aktiv());
		assertTrue(c.problem().contains("ftp"));
	}

	@Test
	void ordnerTypOhneQuelleIstInaktiv() throws IOException {
		assertFalse(laden("{\"quelle_typ\":\"ordner\"}").aktiv());
		assertTrue(laden("{\"quelle_typ\":\"ORDNER\",\"quelle\":\"x\"}").aktiv());
	}

	@Test
	void intervallWirdBegrenzt() throws IOException {
		assertEquals(10, laden("{\"quelle\":\"x\",\"intervall_s\":1}").intervallS);
		assertEquals(86_400, laden("{\"quelle\":\"x\",\"intervall_s\":99999999}").intervallS);
		assertEquals(0, laden("{\"quelle\":\"x\",\"intervall_s\":0}").intervallS, "0 = nur Beitritt und Bereichswechsel");
		assertEquals(10, laden("{\"quelle\":\"x\",\"intervall_s\":-5}").intervallS);
	}

	@Test
	void tokenErscheintNieInTextausgaben() throws IOException {
		Config c = laden("{\"quelle_typ\":\"http\",\"url\":\"https://user:passwort@koordinator.example\",\"token\":\"geheim123\"}");
		assertFalse(c.toString().contains("geheim123"));
		assertFalse(c.beschreibung().contains("geheim123"));
		assertFalse(c.toString().contains("passwort"), "auch Zugangsdaten in der URL nicht ausgeben");
		assertTrue(c.beschreibung().contains("gesetzt"));
	}
}
