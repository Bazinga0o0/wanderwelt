package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

class StarterDateiTest {
	@TempDir
	Path tmp;

	private StarterDatei.Ergebnis lesen(String json) throws IOException {
		Path f = tmp.resolve("s.json");
		Files.writeString(f, json);
		return StarterDatei.lesen(f, pid -> pid == 4242);
	}

	@Test
	void gueltigeDateiWirdGelesen() throws IOException {
		StarterDatei.Ergebnis e = lesen("{\"version\":1,\"laeuft\":true,\"port\":8123,\"token\":\" geheim \",\"pid\":4242,"
			+ "\"gruppen\":[{\"adresse\":\"mc.example:15565\",\"name\":\"A\"},{\"adresse\":\"\"},{\"name\":\"ohne\"},7]}");
		assertNull(e.problem());
		assertEquals(8123, e.inhalt().port());
		assertEquals("geheim", e.inhalt().token());
		assertEquals(List.of("mc.example:15565"), e.inhalt().adressen());
	}

	@Test
	void ohneLaeuftUndOhnePidIstGueltigWieImVertrag() throws IOException {
		StarterDatei.Ergebnis e = lesen("{\"version\":1,\"port\":5,\"token\":\"t\",\"gruppen\":[]}");
		assertNull(e.problem());
		assertTrue(e.inhalt().adressen().isEmpty());
	}

	@Test
	void ungueltigeDateien() throws IOException {
		String[] schlecht = {
			"{\"version\":1,\"laeuft\":false,\"port\":5,\"token\":\"t\",\"pid\":4242}",
			"{\"version\":1,\"laeuft\":\"nein\",\"port\":5,\"token\":\"t\",\"pid\":4242}",
			"{\"version\":1,\"port\":5,\"token\":\"t\",\"pid\":999}", // Prozess tot
			"{\"port\":5,\"token\":\"t\"}", // Version fehlt
			"{\"version\":3,\"port\":5,\"token\":\"t\"}",
			"{\"version\":1,\"port\":-5,\"token\":\"t\"}",
			"{\"version\":1,\"port\":65536,\"token\":\"t\"}",
			"{\"version\":1,\"token\":\"t\"}",
			"{\"version\":1,\"port\":5,\"token\":\"  \"}",
			"{\"version\":1,\"port\":{},\"token\":\"t\"}",
			"{\"version\":1,\"port\":5,\"token\":\"t\"",
			"null", "42", "\"x\"", "[]",
		};
		for (String s : schlecht) {
			StarterDatei.Ergebnis e = lesen(s);
			assertNotNull(e.problem(), s);
			assertNull(e.inhalt(), s);
		}
	}

	@Test
	void problemTexteNennenNieDasGeheimnis() throws IOException {
		String g = "TOPSECRET-4711";
		for (String s : new String[] {
			"{\"version\":1,\"laeuft\":false,\"port\":5,\"token\":\"" + g + "\"}",
			"{\"version\":1,\"port\":70000,\"token\":\"" + g + "\"}",
			"{\"version\":1,\"port\":5,\"token\":\"" + g + "\",\"pid\":999}",
			"{\"version\":9,\"port\":5,\"token\":\"" + g + "\"}",
			"{" + g + "}",
		}) {
			assertFalse(lesen(s).problem().contains(g), s);
		}
	}

	@Test
	void dateiFehlt() {
		StarterDatei.Ergebnis e = StarterDatei.lesen(tmp.resolve("nichts.json"), pid -> true);
		assertNotNull(e.problem());
		assertTrue(e.problem().contains("laeuft nicht"), e.problem());
	}

	@Test
	void zuGrosseDateiWirdAbgelehnt() throws IOException {
		Path f = tmp.resolve("gross.json");
		Files.writeString(f, "{\"version\":1,\"port\":5,\"token\":\"t\",\"x\":\"" + "a".repeat(300_000) + "\"}");
		assertNotNull(StarterDatei.lesen(f, p -> true).problem());
	}

	@Test
	void standardPfad() {
		Path p = StarterDatei.standardPfad(Map.of("LOCALAPPDATA", "C:\\Users\\x\\AppData\\Local")::get, "C:\\Users\\x");
		assertEquals(Path.of("C:\\Users\\x\\AppData\\Local", "wanderwelt", "lodsync-starter.json"), p);
		// WANDERWELT_HOME hat Vorrang (wie beim Starter)
		p = StarterDatei.standardPfad(Map.of("WANDERWELT_HOME", "D:\\daten", "LOCALAPPDATA", "C:\\l")::get, "C:\\Users\\x");
		assertEquals(Path.of("D:\\daten", "lodsync-starter.json"), p);
		// ohne beides: Benutzerordner
		p = StarterDatei.standardPfad(k -> null, "C:\\Users\\x");
		assertEquals(Path.of("C:\\Users\\x", "AppData", "Local", "wanderwelt", "lodsync-starter.json"), p);
		p = StarterDatei.standardPfad(Map.of("LOCALAPPDATA", "  ")::get, "C:\\Users\\x");
		assertEquals(Path.of("C:\\Users\\x", "AppData", "Local", "wanderwelt", "lodsync-starter.json"), p);
	}

	@Test
	void prozessLebtErkenntLaufendenUndToten() {
		assertTrue(StarterDatei.prozessLebt(ProcessHandle.current().pid()));
		assertFalse(StarterDatei.prozessLebt(Integer.MAX_VALUE - 7));
	}
}
