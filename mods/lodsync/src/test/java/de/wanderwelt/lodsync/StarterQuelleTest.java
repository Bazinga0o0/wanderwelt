package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.IntPredicate;
import java.util.function.LongPredicate;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.Timeout;
import org.junit.jupiter.api.io.TempDir;

/**
 * StarterQuelle gegen einen Weiterleiter-Ersatz (JDK-HttpServer, nur Test-Code): prueft wie der echte
 * Weiterleiter {@code X-Wanderwelt-Token} und {@code X-Wanderwelt-Server}, lehnt sonst mit 401/403/404 ab und
 * reicht an den {@link TestDienst} weiter (der ein Bearer-Token erwartet, wie ihn der Starter dem Koordinator gibt).
 * Der echte Go-Weiterleiter ist in den Go-Tests und im Ende-zu-Ende-Beleg (docs) geprueft.
 */
@Timeout(60)
class StarterQuelleTest {
	private static final String GEHEIMNIS = "starter-geheimnis-0123456789abcdef0123456789abcdef";
	private static final String SERVER = "mc.example.org:15565";
	private static final String DIENST_TOKEN = "dienst-token-4711";
	private static final int DV = 4321;

	@TempDir
	Path tmp;
	Path regionen;
	Path datei;
	TestDienst dienst;
	HttpServer weiter;
	final List<String> kopfLog = Collections.synchronizedList(new ArrayList<>());
	final AtomicReference<String> geheimnis = new AtomicReference<>(GEHEIMNIS);
	StarterQuelle quelle;
	volatile String serverAdresse = SERVER;
	volatile boolean pidLebt = true;

	@BeforeEach
	void aufbauen() throws IOException {
		regionen = Files.createDirectory(tmp.resolve("regionen"));
		datei = tmp.resolve(StarterDatei.DATEI_NAME);
		dienst = new TestDienst(regionen, DIENST_TOKEN, DV).start();
		weiter = HttpServer.create(new InetSocketAddress(InetAddress.getLoopbackAddress(), 0), 0);
		weiter.createContext("/", this::behandeln);
		weiter.start();
	}

	@AfterEach
	void abbauen() {
		if (quelle != null) {
			quelle.schliessen();
		}
		weiter.stop(0);
		dienst.close();
	}

	int port() {
		return weiter.getAddress().getPort();
	}

	private void behandeln(HttpExchange ex) throws IOException {
		try (ex) {
			String t = ex.getRequestHeaders().getFirst("X-Wanderwelt-Token");
			String s = ex.getRequestHeaders().getFirst("X-Wanderwelt-Server");
			String auth = ex.getRequestHeaders().getFirst("Authorization");
			kopfLog.add(ex.getRequestURI().getPath() + " token=" + (t == null ? "-" : t.equals(geheimnis.get()) ? "ok" : "falsch")
				+ " server=" + s + " authorization=" + (auth == null ? "-" : "da"));
			if (t == null || !t.equals(geheimnis.get())) {
				antwort(ex, 401);
				return;
			}
			if (s == null || !s.toLowerCase(java.util.Locale.ROOT).replace(".:", ":").equals(SERVER)) { // wie der Weiterleiter: Gross/Klein, Punkt am Ende egal
				antwort(ex, 404);
				return;
			}
			try {
				HttpRequest r = HttpRequest.newBuilder(URI.create(dienst.url() + ex.getRequestURI().toString()))
					.header("Authorization", "Bearer " + DIENST_TOKEN).GET().build();
				HttpResponse<InputStream> a = HttpClient.newHttpClient().send(r, HttpResponse.BodyHandlers.ofInputStream());
				ex.getResponseHeaders().add("Content-Type", a.headers().firstValue("Content-Type").orElse("application/octet-stream"));
				ex.sendResponseHeaders(a.statusCode(), 0);
				try (InputStream in = a.body(); OutputStream out = ex.getResponseBody()) {
					in.transferTo(out);
				}
			} catch (InterruptedException e) {
				Thread.currentThread().interrupt();
			}
		}
	}

	private static void antwort(HttpExchange ex, int status) throws IOException {
		ex.sendResponseHeaders(status, -1);
	}

	private void dateiSchreiben(String json) throws IOException {
		Files.writeString(datei, json);
	}

	private String gueltig(int port, String token) {
		return "{\"version\":1,\"laeuft\":true,\"port\":" + port + ",\"token\":\"" + token + "\",\"pid\":" + ProcessHandle.current().pid()
			+ ",\"gruppen\":[{\"adresse\":\"" + SERVER + "\",\"name\":\"Gruppe\"}]}";
	}

	private StarterQuelle neu() {
		LongPredicate lebt = pid -> pidLebt;
		IntPredicate erreichbar = StarterQuelle::erreichbar;
		quelle = new StarterQuelle(datei, () -> serverAdresse, DV, HttpQuelleTest.schnell(), lebt, erreichbar);
		return quelle;
	}

	private void region(int rx, int rz, int[]... chunks) throws IOException {
		McaBauer.Chunk[] cs = new McaBauer.Chunk[chunks.length];
		for (int i = 0; i < chunks.length; i++) {
			int[] c = chunks[i];
			cs[i] = new McaBauer.Chunk(c[0], c[1], c[2], 2, McaBauer.nutz(rx * 32 + c[0], rz * 32 + c[1], c[2], 40 + i));
		}
		McaBauer.schreibe(regionen, rx, rz, cs);
	}

	private AbgleichBericht abgleich(HttpQuelleTest.Sammler s) throws InterruptedException {
		return quelle.abgleichen(new int[] {0, 0}, s);
	}

	// ------------------------------------------------------------------------------------------------

	@Test
	void holtAlleChunksUeberDenWeiterleiterMitDenKopfzeilen() throws Exception {
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1001}, new int[] {0, 1, 1002});
		region(-1, 0, new int[] {31, 0, 2000});
		dateiSchreiben(gueltig(port(), GEHEIMNIS));
		neu();
		HttpQuelleTest.Sammler s = new HttpQuelleTest.Sammler();
		AbgleichBericht b = abgleich(s);
		assertNull(b.abbruch, b.zusammenfassung());
		assertEquals(4, s.geliefert.size());
		assertEquals(4, b.chunksUebergeben);
		// Jede Anfrage trug beide Kopfzeilen und kein Bearer-Token der Mod
		assertFalse(kopfLog.isEmpty());
		for (String l : kopfLog) {
			assertTrue(l.contains("token=ok") && l.contains("server=" + SERVER) && l.contains("authorization=-"), l);
		}
		assertTrue(kopfLog.getFirst().startsWith("/v1/lod/stand"), kopfLog.toString());
	}

	@Test
	void dateiFehltTutNichtsUndMeldetEinmal() throws Exception {
		neu();
		for (int i = 0; i < 3; i++) {
			AbgleichBericht b = abgleich(new HttpQuelleTest.Sammler());
			assertNotNull(b.abbruch);
			assertTrue(b.abbruch.contains("Starter"), b.abbruch);
			assertEquals(0, b.anfragen);
		}
		assertEquals(1, quelle.logMeldungen(), "dieselbe Ursache steht nur einmal im Log");
		assertTrue(kopfLog.isEmpty());
	}

	@Test
	void laeuftFalseUndToterProzessUndKaputteDateiTunNichts() throws Exception {
		neu();
		String[] faelle = {
			"{\"version\":1,\"laeuft\":false,\"port\":" + port() + ",\"token\":\"" + GEHEIMNIS + "\",\"pid\":1}",
			"{\"version\":1,\"laeuft\":false,\"port\":0,\"token\":\"\",\"pid\":1,\"gruppen\":[]}",
			"{\"version\":2,\"port\":" + port() + ",\"token\":\"" + GEHEIMNIS + "\"}",
			"{\"version\":1,\"port\":0,\"token\":\"" + GEHEIMNIS + "\"}",
			"{\"version\":1,\"port\":70000,\"token\":\"" + GEHEIMNIS + "\"}",
			"{\"version\":1,\"port\":" + port() + ",\"token\":\"\"}",
			"{\"version\":1,\"port\":" + port() + "}",
			"{\"version\":1,\"port\":\"x\",\"token\":\"" + GEHEIMNIS + "\"}",
			"keine json " + GEHEIMNIS,
			"[1,2]",
			"",
		};
		for (String f : faelle) {
			dateiSchreiben(f);
			AbgleichBericht b = abgleich(new HttpQuelleTest.Sammler());
			assertNotNull(b.abbruch, f);
			assertEquals(0, b.anfragen, f);
			assertFalse(b.abbruch.contains(GEHEIMNIS), "das Geheimnis steht nie in einer Meldung: " + b.abbruch);
		}
		// Prozess tot (Rest eines abgestuerzten Starters)
		pidLebt = false;
		dateiSchreiben(gueltig(port(), GEHEIMNIS));
		AbgleichBericht b = abgleich(new HttpQuelleTest.Sammler());
		assertNotNull(b.abbruch);
		assertTrue(b.abbruch.contains("laeuft nicht mehr"), b.abbruch);
		assertTrue(kopfLog.isEmpty(), "keine Anfrage an einen toten Starter: " + kopfLog);
	}

	@Test
	void portNichtErreichbarTutNichts() throws Exception {
		int frei;
		try (ServerSocket ss = new ServerSocket(0, 1, InetAddress.getLoopbackAddress())) {
			frei = ss.getLocalPort();
		}
		dateiSchreiben(gueltig(frei, GEHEIMNIS));
		neu();
		AbgleichBericht b = abgleich(new HttpQuelleTest.Sammler());
		assertNotNull(b.abbruch);
		assertTrue(b.abbruch.contains("nicht erreichbar"), b.abbruch);
		assertEquals(0, b.anfragen);
		abgleich(new HttpQuelleTest.Sammler());
		assertEquals(1, quelle.logMeldungen());
	}

	@Test
	void serverOhneGruppeOderOhneVerbindungTutNichts() throws Exception {
		dateiSchreiben(gueltig(port(), GEHEIMNIS));
		neu();
		serverAdresse = "anderer.example.org:25565";
		AbgleichBericht b = abgleich(new HttpQuelleTest.Sammler());
		assertNotNull(b.abbruch);
		assertTrue(b.abbruch.contains("keiner Wanderwelt-Gruppe"), b.abbruch);
		serverAdresse = null;
		b = abgleich(new HttpQuelleTest.Sammler());
		assertNotNull(b.abbruch);
		assertTrue(kopfLog.isEmpty());
		// Gross-/Kleinschreibung und Punkt am Ende zaehlen nicht (wie AdressFilter)
		serverAdresse = "MC.Example.Org.:15565";
		region(0, 0, new int[] {0, 0, 1000});
		b = abgleich(new HttpQuelleTest.Sammler());
		assertNull(b.abbruch, String.valueOf(b.abbruch));
		assertEquals(1, b.chunksUebergeben);
	}

	@Test
	void leereGruppenlisteHeisstDerWeiterleiterEntscheidet() throws Exception {
		dateiSchreiben("{\"version\":1,\"port\":" + port() + ",\"token\":\"" + GEHEIMNIS + "\",\"pid\":" + ProcessHandle.current().pid() + ",\"gruppen\":[]}");
		neu();
		region(0, 0, new int[] {0, 0, 1000});
		serverAdresse = "unbekannt.example.org:1";
		AbgleichBericht b = abgleich(new HttpQuelleTest.Sammler());
		// Der Weiterleiter antwortet 404: kein Absturz, klare Meldung, keine Chunks
		assertNotNull(b.abbruch);
		assertEquals(0, b.chunksUebergeben);
		assertFalse(kopfLog.isEmpty());
	}

	@Test
	void falschesGeheimnisWirdAbgelehntOhneWiederholungUndOhneGeheimnisImText() throws Exception {
		dateiSchreiben(gueltig(port(), "falsch-" + GEHEIMNIS));
		neu();
		AbgleichBericht b = abgleich(new HttpQuelleTest.Sammler());
		assertNotNull(b.abbruch);
		assertTrue(b.abbruch.contains("Starter-Weiterleiter lehnt ab") && b.abbruch.contains("401"), b.abbruch);
		assertFalse(b.abbruch.contains("falsch-" + GEHEIMNIS) || b.abbruch.contains(GEHEIMNIS));
		assertEquals(1, kopfLog.size(), "401 wird nicht wiederholt");
	}

	@Test
	void starterNeuStartKommtMitNeuemGeheimnisZurecht() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		dateiSchreiben(gueltig(port(), GEHEIMNIS));
		neu();
		AbgleichBericht b = abgleich(new HttpQuelleTest.Sammler());
		assertNull(b.abbruch);
		// Der Starter wird neu gestartet: anderes Geheimnis in der Datei
		geheimnis.set("neu-" + GEHEIMNIS);
		dateiSchreiben(gueltig(port(), "neu-" + GEHEIMNIS));
		kopfLog.clear();
		HttpQuelleTest.Sammler s = new HttpQuelleTest.Sammler();
		b = abgleich(s);
		assertNull(b.abbruch, String.valueOf(b.abbruch));
		assertEquals(1, s.geliefert.size());
		assertTrue(kopfLog.stream().allMatch(l -> l.contains("token=ok")), kopfLog.toString());
		// Und wenn die Datei ganz weg ist (Starter beendet) und wiederkommt, laeuft es wieder
		Files.delete(datei);
		assertNotNull(abgleich(new HttpQuelleTest.Sammler()).abbruch);
		dateiSchreiben(gueltig(port(), "neu-" + GEHEIMNIS));
		assertNull(abgleich(new HttpQuelleTest.Sammler()).abbruch);
	}

	@Test
	void merkstandBleibtBeiGleicherDateiUndMeldungWirdNachErholungErneuertGemeldet() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		dateiSchreiben(gueltig(port(), GEHEIMNIS));
		neu();
		HttpQuelleTest.Sammler s = new HttpQuelleTest.Sammler();
		AbgleichBericht b = abgleich(s);
		assertEquals(1, b.regionenGeholt);
		b = abgleich(s);
		assertEquals(1, b.regionenUebersprungen, "unveraenderte Region wird nicht noch einmal geholt (Merkstand bleibt)");
		// Stoerung, Erholung, Stoerung: jede neue Stoerung wird gemeldet
		Files.delete(datei);
		abgleich(s);
		abgleich(s);
		assertEquals(1, quelle.logMeldungen());
		dateiSchreiben(gueltig(port(), GEHEIMNIS));
		abgleich(s);
		Files.delete(datei);
		abgleich(s);
		assertEquals(2, quelle.logMeldungen());
	}

	@Test
	void beschreibungNenntKeinGeheimnis() throws Exception {
		dateiSchreiben(gueltig(port(), GEHEIMNIS));
		neu();
		abgleich(new HttpQuelleTest.Sammler());
		assertFalse(quelle.beschreibung().contains(GEHEIMNIS));
		assertFalse(new StarterDatei.Inhalt(1, GEHEIMNIS, List.of()).toString().contains(GEHEIMNIS));
	}
}
