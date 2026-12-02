package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.ByteArrayOutputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.net.ServerSocket;
import java.net.URI;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.FileTime;
import java.time.Duration;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Collections;
import java.util.Map;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicLong;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.Timeout;
import org.junit.jupiter.api.io.TempDir;

/** HttpQuelle gegen den {@link TestDienst} (JDK-HttpServer auf 127.0.0.1, freier Port). */
@Timeout(60)
class HttpQuelleTest {
	private static final String TOKEN = "geheimes-token-4711";
	private static final int DV = 4321;
	private static final AtomicLong MTIME = new AtomicLong(1_700_000_000_000L);

	@TempDir
	Path ordner;
	TestDienst dienst;
	HttpQuelle quelle;

	/** Kleine Zeiten, damit Fehlertests schnell laufen. */
	static HttpEinstellungen schnell() {
		return new HttpEinstellungen(Duration.ofSeconds(2), Duration.ofSeconds(5), Duration.ofMillis(600), 4,
			10, 2000, 2 * 1024 * 1024, 64L * 1024 * 1024, 1024 * 1024, 3);
	}

	@BeforeEach
	void aufbauen() throws IOException {
		dienst = new TestDienst(ordner, TOKEN, DV).start();
		quelle = neueQuelle(TOKEN, DV, schnell());
	}

	@AfterEach
	void abbauen() {
		quelle.schliessen();
		dienst.close();
	}

	HttpQuelle neueQuelle(String token, int dv, HttpEinstellungen cfg) {
		return new HttpQuelle(URI.create(dienst.url()), token, dv, cfg);
	}

	/** Schreibt eine Region mit den Chunks {lokalX, lokalZ, zeit}; Nutzdaten ableitbar (McaBauer.nutz). */
	void region(int rx, int rz, int[]... chunks) throws IOException {
		McaBauer.Chunk[] cs = new McaBauer.Chunk[chunks.length];
		for (int i = 0; i < chunks.length; i++) {
			int[] c = chunks[i];
			cs[i] = new McaBauer.Chunk(c[0], c[1], c[2], 2, McaBauer.nutz(rx * 32 + c[0], rz * 32 + c[1], c[2], 40 + i));
		}
		Path p = McaBauer.schreibe(ordner, rx, rz, cs);
		Files.setLastModifiedTime(p, FileTime.fromMillis(MTIME.addAndGet(1000)));
	}

	/** Haken, der vor jeder Annahme laeuft (kann blockieren, um eine langsame Einspeisung nachzubilden). */
	interface Haken {
		void vor(QuellChunk c) throws InterruptedException;
	}

	/** Empfaenger mit der echten Vorrangregel; merkt, was geliefert wurde. Nebenlaeufig lesbar (Vorrang ist synchronisiert). */
	static final class Sammler implements ChunkEmpfaenger {
		final Vorrang vorrang = new Vorrang();
		final Map<String, QuellChunk> geliefert = Collections.synchronizedMap(new LinkedHashMap<>());
		final List<String> reihenfolge = Collections.synchronizedList(new ArrayList<>());
		volatile Ergebnis antwort = Ergebnis.VERARBEITET;
		volatile int limit = Integer.MAX_VALUE;
		volatile int angenommen;
		volatile int neueVerlaeufe;
		volatile boolean abbruch;
		volatile Haken haken;

		@Override
		public void neuerVerlauf() {
			neueVerlaeufe++;
			vorrang.eingespeistVergessen();
		}

		@Override
		public boolean weiter() {
			return !abbruch && angenommen < limit;
		}

		@Override
		public int platz() {
			return limit == Integer.MAX_VALUE ? Integer.MAX_VALUE : Math.max(0, limit - angenommen);
		}

		@Override
		public boolean interessiert(int x, int z, long zeit) {
			return vorrang.darfEinspeisen(x, z, zeit);
		}

		@Override
		public Ergebnis annehmen(QuellChunk c) throws InterruptedException {
			angenommen++;
			Haken h = haken;
			if (h != null) {
				h.vor(c);
			}
			String k = c.chunkX() + "," + c.chunkZ();
			geliefert.put(k, c);
			reihenfolge.add(k);
			if (antwort == Ergebnis.VERARBEITET) {
				vorrang.eingespeist(c.chunkX(), c.chunkZ(), c.zeit());
			}
			return antwort;
		}
	}

	private static String alles(AbgleichBericht b) {
		return b.zusammenfassung() + " " + String.join(" | ", b.meldungen) + " " + b.abbruch;
	}

	private AbgleichBericht abgleich(Sammler s) throws InterruptedException {
		return quelle.abgleichen(new int[] {0, 0}, s);
	}

	private List<String> regionAnfragen() {
		return dienst.log().stream().filter(l -> l.contains("/v1/lod/region/")).toList();
	}

	// ------------------------------------------------------------------------------------------------

	@Test
	void ersterAbgleichLiefertAlleChunksUndOrdnetRegionenNachNaehe() throws Exception {
		region(5, 5, new int[] {0, 0, 3000});
		region(-1, 0, new int[] {31, 0, 2000}, new int[] {30, 0, 2001});
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1001}, new int[] {0, 1, 1002});
		Sammler s = new Sammler();
		AbgleichBericht b = abgleich(s);

		assertNull(b.abbruch, alles(b));
		assertEquals(6, s.geliefert.size());
		assertEquals(3, b.regionenGesamt);
		assertEquals(3, b.regionenGeholt);
		assertEquals(6, b.chunksUebergeben);
		assertEquals(6, b.chunksGesehen);
		assertEquals(4, b.anfragen, "Stand plus drei Regionen");
		assertTrue(b.bytes > 0);
		// Reihenfolge der Regionsanfragen: Region 0,0 (Spieler darin), -1,0 (angrenzend), 5,5 (fern)
		List<String> r = regionAnfragen();
		assertTrue(r.get(0).contains("/region/0/0?since=0"), r.toString());
		assertTrue(r.get(1).contains("/region/-1/0?since=0"), r.toString());
		assertTrue(r.get(2).contains("/region/5/5?since=0"), r.toString());
		// Inhalte unveraendert uebernommen (Kompressionsbyte und Daten)
		QuellChunk c = s.geliefert.get("1,0");
		assertEquals(2, c.roh().version());
		assertEquals(1001, c.zeit());
		assertEquals(41, c.roh().daten().length);
		assertArrayEquals(McaBauer.nutz(1, 0, 1001, 41), c.roh().daten());
		QuellChunk n = s.geliefert.get("-1,0");
		assertNotNull(n, "negative Koordinaten: Region -1,0 lokal 31,0");
		assertArrayEquals(McaBauer.nutz(-1, 0, 2000, 40), n.roh().daten());
	}

	@Test
	void sinceFolgtDemZeitstempelDerRegionNichtDerUhr() throws Exception {
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1001}, new int[] {0, 1, 1002});
		Sammler s = new Sammler();
		abgleich(s);
		dienst.logLeeren();
		// Aenderung: Chunk 1,0 neuer, Chunk 5,5 neu
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1500}, new int[] {0, 1, 1002}, new int[] {5, 5, 2000});
		AbgleichBericht b = abgleich(s);
		assertTrue(regionAnfragen().get(0).contains("since=1001"), "juengster Stand 1002 minus 1: " + regionAnfragen());
		assertEquals(List.of("0,0", "1,0", "0,1", "1,0", "5,5"), s.reihenfolge);
		// Satz 0,1 (zeit 1002 == juengster) wird noch einmal gesendet, die Vorrangregel erkennt ihn als schon eingespeist
		assertEquals(1, b.chunksAbgelehnt, alles(b));
		assertEquals(2, b.chunksUebergeben, alles(b));
		assertEquals(1500, s.geliefert.get("1,0").zeit());
		assertEquals(2000, s.geliefert.get("5,5").zeit());
	}

	@Test
	void unveraenderteRegionenWerdenUebersprungen() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		region(1, 0, new int[] {0, 0, 1000});
		Sammler s = new Sammler();
		abgleich(s);
		assertEquals(2, quelle.gemerkteRegionen());
		dienst.logLeeren();

		AbgleichBericht b = abgleich(s);
		assertEquals(2, b.regionenUebersprungen);
		assertEquals(0, b.regionenGeholt);
		assertEquals(1, b.anfragen, "nur /stand");
		assertEquals(0, dienst.anzahl("/v1/lod/region/"));

		// nur Region 1,0 aendert sich
		region(1, 0, new int[] {0, 0, 1700});
		dienst.logLeeren();
		b = abgleich(s);
		assertEquals(1, b.regionenUebersprungen);
		assertEquals(1, b.regionenGeholt);
		assertEquals(1, dienst.anzahl("/region/1/0?since=999"), dienst.log().toString());
		assertEquals(0, dienst.anzahl("/region/0/0"));
	}

	@Test
	void zuruecksetzenHoltAllesNeu() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		abgleich(new Sammler());
		quelle.zuruecksetzen();
		dienst.logLeeren();
		AbgleichBericht b = abgleich(new Sammler());
		assertEquals(1, b.regionenGeholt);
		assertTrue(regionAnfragen().get(0).contains("since=0"));
	}

	@Test
	void leereRegionenImStandWerdenNichtAngefragt() throws Exception {
		Files.write(ordner.resolve("r.7.7.mca"), new byte[0]);
		region(0, 0, new int[] {0, 0, 1000});
		AbgleichBericht b = abgleich(new Sammler());
		assertEquals(1, b.regionenGesamt);
		assertEquals(1, dienst.anzahl("/v1/lod/region/"));
	}

	// ---- Auth, Datenversion --------------------------------------------------------------------

	@Test
	void falschesTokenGibtMeldungOhneAbsturzOhneWiederholungOhneTokenImText() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		HttpQuelle falsch = neueQuelle("anderes-token", DV, schnell());
		try {
			Sammler s = new Sammler();
			AbgleichBericht b = falsch.abgleichen(new int[] {0, 0}, s);
			assertNotNull(b.abbruch);
			assertTrue(b.abbruch.contains("Token") && b.abbruch.contains("401"), b.abbruch);
			assertTrue(s.geliefert.isEmpty());
			assertEquals(1, b.anfragen, "401 wird nicht wiederholt");
			assertEquals(0, b.wiederholungen);
			assertFalse(alles(b).contains("anderes-token"));
			assertFalse(falsch.beschreibung().contains("anderes-token"));
		} finally {
			falsch.schliessen();
		}
		// 403 ist ebenfalls "Token abgelehnt"
		dienst.fehlerBei("/v1/lod/stand", 1, 403, null);
		AbgleichBericht b403 = abgleich(new Sammler());
		assertTrue(b403.abbruch.contains("Token") && b403.abbruch.contains("403"), b403.abbruch);
		assertEquals(0, b403.wiederholungen);
		// ohne Token
		HttpQuelle ohne =neueQuelle("", DV, schnell());
		try {
			AbgleichBericht b = ohne.abgleichen(new int[] {0, 0}, new Sammler());
			assertTrue(b.abbruch.contains("401"), b.abbruch);
		} finally {
			ohne.schliessen();
		}
	}

	@Test
	void richtigesTokenWirdAlsBearerGesendetUndNieAusgegeben() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		AbgleichBericht b = abgleich(new Sammler());
		assertNull(b.abbruch);
		assertFalse(alles(b).contains(TOKEN));
		assertFalse(quelle.beschreibung().contains(TOKEN));
		assertFalse(dienst.log().stream().anyMatch(l -> l.contains("401")));
	}

	@Test
	void abweichendeDatenversionLiefertKeineChunksUndMeldetKlar() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		dienst.dataVersion = DV + 1;
		dienst.mcVersion = "26.3";
		Sammler s = new Sammler();
		AbgleichBericht b = abgleich(s);
		assertTrue(b.datenversionFalsch);
		assertTrue(s.geliefert.isEmpty());
		assertEquals(0, dienst.anzahl("/v1/lod/region/"), "keine Regionsdaten holen");
		assertTrue(b.abbruch.contains(String.valueOf(DV + 1)) && b.abbruch.contains(String.valueOf(DV)) && b.abbruch.contains("26.3"), b.abbruch);
		// danach wieder passend: es geht ohne Neustart weiter
		dienst.dataVersion = DV;
		AbgleichBericht b2 = abgleich(s);
		assertFalse(b2.datenversionFalsch);
		assertEquals(1, s.geliefert.size());
	}

	// ---- Wiederholung --------------------------------------------------------------------------

	@Test
	void zweimal429DannErfolg() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		dienst.fehlerBei("/v1/lod/region/0/0", 2, 429, "0");
		Sammler s = new Sammler();
		AbgleichBericht b = abgleich(s);
		assertNull(b.abbruch, alles(b));
		assertEquals(1, s.geliefert.size());
		assertEquals(2, b.wiederholungen);
		assertEquals(0, b.regionenFehler);
		assertEquals(4, b.anfragen, "Stand, 2 x 429, Erfolg");
		assertEquals(3, dienst.anzahl("/region/0/0"));
	}

	@Test
	void dienstVollWirdLaengerAbgewartetAlsEinNetzfehler() throws Exception {
		// 6 x 429 hintereinander: mehr als maxVersuche (4), aber das 429-Budget (30) reicht
		region(0, 0, new int[] {0, 0, 1000});
		dienst.fehlerBei("/v1/lod/region/0/0", 6, 429, "0");
		Sammler s = new Sammler();
		AbgleichBericht b = abgleich(s);
		assertNull(b.abbruch, alles(b));
		assertEquals(0, b.regionenFehler, alles(b));
		assertEquals(1, s.geliefert.size());
		assertEquals(6, b.wiederholungen);
		assertEquals(7, dienst.anzahl("/region/0/0"));
	}

	@Test
	void dauerhaftes429GibtNachDemBudgetAuf() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		dienst.fehlerBei("/v1/lod/region/0/0", 1000, 429, "0");
		HttpEinstellungen e = new HttpEinstellungen(Duration.ofSeconds(2), Duration.ofSeconds(5), Duration.ofMillis(600), 4,
			10, 2000, 2 * 1024 * 1024, 64L * 1024 * 1024, 1024 * 1024, 3, 3);
		HttpQuelle q = neueQuelle(TOKEN, DV, e);
		try {
			Sammler s = new Sammler();
			AbgleichBericht b = q.abgleichen(new int[] {0, 0}, s);
			assertEquals(1, b.regionenFehler, alles(b));
			assertEquals(0, s.geliefert.size());
			assertEquals(4, dienst.anzahl("/region/0/0"), "1 Versuch + 3 Wartezeiten");
			assertTrue(alles(b).contains("Wartezeiten aufgegeben"), alles(b));
			assertEquals(0, q.gemerkteRegionen());
		} finally {
			q.schliessen();
		}
	}

	@Test
	void retryAfterWirdBeachtet() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		dienst.fehlerBei("/v1/lod/stand", 1, 503, "1");
		long t0 = System.nanoTime();
		Sammler s = new Sammler();
		AbgleichBericht b = abgleich(s);
		long ms = (System.nanoTime() - t0) / 1_000_000;
		assertEquals(1, s.geliefert.size());
		assertEquals(1, b.wiederholungen);
		assertTrue(ms >= 950, "Retry-After 1 s wurde abgewartet: " + ms + " ms");
	}

	@Test
	void retryAfterIstNachObenBegrenzt() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		dienst.fehlerBei("/v1/lod/stand", 1, 429, "3600");
		long t0 = System.nanoTime();
		AbgleichBericht b = abgleich(new Sammler());
		long ms = (System.nanoTime() - t0) / 1_000_000;
		assertNull(b.abbruch, alles(b));
		assertTrue(ms < 5000, "Obergrenze maxWarteMs (2000) gilt auch fuer Retry-After: " + ms + " ms");
	}

	@Test
	void dauerhaftes503GibtNachVersuchenAufUndMachtMitDenAnderenRegionenWeiter() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		region(1, 0, new int[] {0, 0, 1001});
		dienst.fehlerBei("/v1/lod/region/0/0", 1000, 503, "0");
		Sammler s = new Sammler();
		AbgleichBericht b = abgleich(s);
		assertEquals(1, b.regionenFehler, alles(b));
		assertEquals(1, s.geliefert.size(), "Region 1,0 kam an");
		assertEquals(4, dienst.anzahl("/region/0/0"), "genau maxVersuche Anfragen");
		assertTrue(alles(b).contains("aufgegeben"), alles(b));
		assertEquals(1, quelle.gemerkteRegionen(), "fehlgeschlagene Region wird nicht gemerkt");
		// Dienst erholt sich: naechster Abgleich holt die fehlende Region
		dienst.fehlerBei("/v1/lod/region/0/0", 0, 503, null);
		AbgleichBericht b2 = abgleich(s);
		assertEquals(2, s.geliefert.size());
		assertEquals(1, b2.regionenGeholt);
		assertEquals(1, b2.regionenUebersprungen);
	}

	@Test
	void dienstDauerhaftKaputtBeendetDenLaufNachDreiRegionenInFolge() throws Exception {
		for (int i = 0; i < 6; i++) {
			region(i, 0, new int[] {0, 0, 1000 + i});
		}
		dienst.fehlerBei("/v1/lod/region/", 10_000, 500, "0");
		AbgleichBericht b = abgleich(new Sammler());
		assertNotNull(b.abbruch);
		assertTrue(b.abbruch.contains("in Folge"), b.abbruch);
		assertEquals(3, b.regionenFehler);
	}

	@Test
	void stand404UndUmleitungSindFehlerOhneWiederholung() throws Exception {
		dienst.fehlerBei("/v1/lod/stand", 1, 302, null);
		AbgleichBericht b = abgleich(new Sammler());
		assertTrue(b.abbruch.contains("Umleitung"), b.abbruch);
		assertEquals(1, b.anfragen);
		dienst.fehlerBei("/v1/lod/stand", 1, 404, null);
		b = abgleich(new Sammler());
		assertTrue(b.abbruch.contains("404"), b.abbruch);
		assertEquals(1, b.anfragen);
	}

	@Test
	void nichtErreichbarerDienstGibtBerichtStattAbsturz() throws Exception {
		int port;
		try (ServerSocket ss = new ServerSocket(0)) {
			port = ss.getLocalPort();
		}
		HttpQuelle weg = new HttpQuelle(URI.create("http://127.0.0.1:" + port), TOKEN, DV,
			new HttpEinstellungen(Duration.ofSeconds(1), Duration.ofSeconds(1), Duration.ofSeconds(1), 2, 5, 50, 1 << 20, 1 << 26, 1 << 20, 3));
		try {
			AbgleichBericht b = weg.abgleichen(new int[] {0, 0}, new Sammler());
			assertTrue(b.abbruch.startsWith("Stand nicht abrufbar"), b.abbruch);
			assertEquals(2, b.anfragen);
			assertFalse(alles(b).contains(TOKEN));
		} finally {
			weg.schliessen();
		}
	}

	@Test
	void unverschluesseltesHttpAnFremdenRechnerWarnt() throws Exception {
		HttpQuelle fremd = new HttpQuelle(URI.create("http://koordinator.invalid:9"), TOKEN, DV,
			new HttpEinstellungen(Duration.ofMillis(300), Duration.ofMillis(300), Duration.ofMillis(300), 1, 1, 1, 1 << 20, 1 << 26, 1 << 20, 3));
		try {
			AbgleichBericht b = fremd.abgleichen(new int[] {0, 0}, new Sammler());
			assertTrue(b.meldungen.stream().anyMatch(m -> m.contains("unverschluesselt")), alles(b));
			assertFalse(alles(b).contains(TOKEN));
		} finally {
			fremd.schliessen();
		}
		// lokal: keine Warnung
		region(0, 0, new int[] {0, 0, 1000});
		assertTrue(abgleich(new Sammler()).meldungen.stream().noneMatch(m -> m.contains("unverschluesselt")));
	}

	// ---- boesartige / kaputte Antworten ----------------------------------------------------------

	private static byte[] kopf(int cx, int cz, int zeit, int laenge, int komp) throws IOException {
		ByteArrayOutputStream b = new ByteArrayOutputStream();
		DataOutputStream o = new DataOutputStream(b);
		o.writeInt(cx);
		o.writeInt(cz);
		o.writeInt(zeit);
		o.writeInt(laenge);
		o.writeByte(komp);
		return b.toByteArray();
	}

	@Test
	void uebergrosseLaengeBrichtDieRegionOhneWiederholungAb() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		region(1, 0, new int[] {0, 0, 1001});
		byte[] boese = kopf(0, 0, 5, Integer.MAX_VALUE, 2);
		dienst.rohAntwort = pfad -> {
			if (pfad.endsWith("/0/0")) {
				return boese;
			}
			try {
				return TestDienst.regionBody(ordner.resolve("r.1.0.mca"), 0);
			} catch (IOException e) {
				throw new RuntimeException(e);
			}
		};
		Sammler s = new Sammler();
		AbgleichBericht b = abgleich(s);
		assertEquals(1, b.regionenFehler, alles(b));
		assertEquals(1, dienst.anzahl("/region/0/0"), "Protokollfehler: keine Wiederholung");
		assertTrue(alles(b).contains("Satzlaenge"), alles(b));
		assertEquals(1, s.geliefert.size(), "die andere Region kam an");
		assertEquals(1, quelle.gemerkteRegionen(), "kaputte Region nicht gemerkt");
	}

	@Test
	void chunkAusAndererRegionWirdAbgelehnt() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		byte[] fremd = cat(kopf(40, 0, 5, 2, 2), new byte[] {1});
		dienst.rohAntwort = pfad -> fremd;
		AbgleichBericht b = abgleich(new Sammler());
		assertEquals(1, b.regionenFehler);
		assertTrue(alles(b).contains("liegt nicht in Region"), alles(b));
	}

	@Test
	void abgeschnittenerStromWirdWiederholtOhneDoppelteLieferung() throws Exception {
		McaBauer.Chunk[] cs = new McaBauer.Chunk[20];
		for (int i = 0; i < cs.length; i++) {
			cs[i] = new McaBauer.Chunk(i, 0, 1000 + i, 2, McaBauer.nutz(i, 0, 1000 + i, 500));
		}
		Path p = McaBauer.schreibe(ordner, 0, 0, cs);
		Files.setLastModifiedTime(p, FileTime.fromMillis(MTIME.addAndGet(1000)));
		dienst.abschneiden(1);
		Sammler s = new Sammler();
		AbgleichBericht b = abgleich(s);
		assertNull(b.abbruch, alles(b));
		assertEquals(1, b.wiederholungen, alles(b));
		assertEquals(20, s.geliefert.size());
		assertEquals(20, s.reihenfolge.size(), "kein Chunk zweimal uebergeben: " + s.reihenfolge);
		assertEquals(20, b.chunksUebergeben, alles(b));
		assertEquals(20 * 500L, b.pufferSpitze, "der Puffer des abgeschnittenen Versuchs wurde verworfen, nicht aufgestockt");
		assertEquals(0, quelle.gepufferteBytes());
		assertEquals(1, quelle.gemerkteRegionen());
	}

	@Test
	void haengenderStromWirdNachLeerlaufAbgebrochen() throws Exception {
		McaBauer.Chunk[] cs = new McaBauer.Chunk[10];
		for (int i = 0; i < cs.length; i++) {
			cs[i] = new McaBauer.Chunk(i, 0, 1000 + i, 2, McaBauer.nutz(i, 0, 1000 + i, 300));
		}
		Path p = McaBauer.schreibe(ordner, 0, 0, cs);
		Files.setLastModifiedTime(p, FileTime.fromMillis(MTIME.addAndGet(1000)));
		dienst.stallNachBytes = 400;
		dienst.stallMs = 20_000;
		HttpQuelle ungeduldig = neueQuelle(TOKEN, DV, new HttpEinstellungen(Duration.ofSeconds(2), Duration.ofSeconds(5),
			Duration.ofMillis(500), 1, 10, 100, 1 << 20, 1 << 26, 1 << 20, 3));
		try {
			long t0 = System.nanoTime();
			Sammler s = new Sammler();
			AbgleichBericht b = ungeduldig.abgleichen(new int[] {0, 0}, s);
			long ms = (System.nanoTime() - t0) / 1_000_000;
			assertEquals(1, b.regionenFehler, alles(b));
			assertTrue(alles(b).contains("Zeitueberschreitung"), alles(b));
			assertTrue(ms < 5000, "Leerlauf 500 ms, nicht die 20 s des Dienstes: " + ms + " ms");
			assertEquals(0, ungeduldig.gemerkteRegionen());
		} finally {
			ungeduldig.schliessen();
		}
	}

	// ---- Zusammenspiel mit dem Empfaenger -----------------------------------------------------------

	@Test
	void fehlerImEmpfaengerHaeltDieRegionOffen() throws Exception {
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1001});
		Sammler s = new Sammler();
		s.antwort = ChunkEmpfaenger.Ergebnis.FEHLER;
		AbgleichBericht b = abgleich(s);
		assertEquals(2, s.geliefert.size());
		assertEquals(0, quelle.gemerkteRegionen(), "Region mit Fehler wird nicht als abgeglichen gemerkt");
		assertTrue(alles(b).contains("nicht vollstaendig"), alles(b));
		// naechster Abgleich holt wieder (since weiterhin 0)
		s.antwort = ChunkEmpfaenger.Ergebnis.VERARBEITET;
		dienst.logLeeren();
		abgleich(s);
		assertTrue(regionAnfragen().get(0).contains("since=0"), regionAnfragen().toString());
		assertEquals(1, quelle.gemerkteRegionen());
	}

	@Test
	void hoechstzahlBeendetDenLaufUndLaesstDieRegionOffen() throws Exception {
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1001}, new int[] {2, 0, 1002});
		region(1, 0, new int[] {0, 0, 1003});
		Sammler s = new Sammler();
		s.limit = 2;
		AbgleichBericht b = abgleich(s);
		assertEquals(2, s.geliefert.size());
		assertTrue(b.gestoppt);
		assertEquals(0, quelle.gemerkteRegionen());
		assertEquals(0, dienst.anzahl("/region/1/0"), "nach dem Stopp keine weitere Region");
		// Folgelauf mit Platz: die uebrigen Chunks kommen, die schon gelieferten werden nicht doppelt uebergeben
		s.limit = Integer.MAX_VALUE;
		abgleich(s);
		assertEquals(4, s.geliefert.size());
		assertEquals(4, s.reihenfolge.size(), s.reihenfolge.toString());
	}

	@Test
	void stoppDesEmpfaengersBeendetSofort() throws Exception {
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1001});
		Sammler s = new Sammler();
		s.antwort = ChunkEmpfaenger.Ergebnis.STOPP;
		AbgleichBericht b = abgleich(s);
		assertTrue(b.gestoppt);
		assertEquals(1, s.geliefert.size());
		assertEquals(0, quelle.gemerkteRegionen());
	}

	@Test
	void bereitsLiveGesehenerChunkWirdNichtGeholtAberRegionGemerkt() throws Exception {
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1001});
		Sammler s = new Sammler();
		s.vorrang.liveGeladen(0, 0, 5000); // live gesehen, neuer als die Quelle
		AbgleichBericht b = abgleich(s);
		assertEquals(1, s.geliefert.size());
		assertEquals(1, b.chunksAbgelehnt);
		assertEquals(1, quelle.gemerkteRegionen());
	}

	@Test
	void sinkendeGenerationVerwirftDenMerkstand() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		dienst.generation = 100L;
		abgleich(new Sammler());
		dienst.generation = 100L;
		AbgleichBericht b = abgleich(new Sammler());
		assertEquals(1, b.regionenUebersprungen);
		dienst.generation = 50L;
		dienst.logLeeren();
		b = abgleich(new Sammler());
		assertEquals(1, b.regionenGeholt, alles(b));
		assertTrue(regionAnfragen().get(0).contains("since=0"));
		assertTrue(alles(b).contains("zurueck"), alles(b));
	}

	@Test
	void steigendeGenerationBehaeltDenMerkstand() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		dienst.epoche = "e1";
		dienst.generation = 100L;
		abgleich(new Sammler());
		dienst.generation = 130L; // Zwischenstaende des Hosts: Nummer steigt, Epoche bleibt
		AbgleichBericht b = abgleich(new Sammler());
		assertEquals(1, b.regionenUebersprungen, alles(b));
		assertEquals(0, b.regionenGeholt, alles(b));
	}

	@Test
	void andereEpocheVerwirftDenMerkstandAuchBeiHoehererGeneration() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		Sammler s = new Sammler(); // derselbe Empfaenger: seine Vorrang-Staende muessen zurueckgesetzt werden
		dienst.epoche = "e1";
		dienst.generation = 100L;
		abgleich(s);
		assertEquals(1, s.angenommen);
		assertEquals(0, s.neueVerlaeufe);
		dienst.epoche = "e2"; // z. B. zurueckgeholter Stand mit hoeherer Nummer
		dienst.generation = 101L;
		dienst.logLeeren();
		AbgleichBericht b = abgleich(s);
		assertEquals(1, b.regionenGeholt, alles(b));
		assertTrue(regionAnfragen().get(0).contains("since=0"), regionAnfragen().toString());
		assertTrue(alles(b).contains("Epoche"), alles(b));
		assertEquals(1, s.neueVerlaeufe);
		assertEquals(2, s.angenommen, "der Chunk (gleicher Zeitstempel) muss neu eingespeist werden duerfen");
		// danach gilt die neue Epoche als Basis
		AbgleichBericht c = abgleich(s);
		assertEquals(1, c.regionenUebersprungen, alles(c));
		assertEquals(1, s.neueVerlaeufe);
	}

	@Test
	void epocheFehltBeiAelterenDiensten() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		dienst.generation = 100L;
		abgleich(new Sammler());
		dienst.generation = 101L;
		AbgleichBericht b = abgleich(new Sammler());
		assertEquals(1, b.regionenUebersprungen, alles(b));
	}

	@Test
	void epocheImStandLesen() throws Exception {
		String r = "\"regionen\":[{\"x\":0,\"z\":0,\"tag\":\"a\",\"chunks\":1}]";
		assertEquals("abc", HttpQuelle.standLesen("{\"generation\":1,\"epoche\":\"abc\",\"data_version\":1," + r + "}").epoche());
		assertEquals("42", HttpQuelle.standLesen("{\"generation\":1,\"epoche\":42,\"data_version\":1," + r + "}").epoche());
		assertEquals("", HttpQuelle.standLesen("{\"generation\":1,\"data_version\":1," + r + "}").epoche());
		assertEquals("", HttpQuelle.standLesen("{\"generation\":1,\"epoche\":null,\"data_version\":1," + r + "}").epoche());
		assertThrows(RegionStrom.ProtokollFehler.class, () -> HttpQuelle.standLesen(
			"{\"generation\":1,\"epoche\":\"" + "e".repeat(129) + "\",\"data_version\":1," + r + "}"));
	}

	// ---- Entkopplung von Download und Einspeisung -----------------------------------------------------

	/** Einstellungen wie {@link #schnell()}, aber mit langem Leerlauf (Tests, in denen der Dienst absichtlich stockt) und Puffergrenze. */
	static HttpEinstellungen mitPuffer(long maxPufferBytes, Duration leerlauf) {
		return new HttpEinstellungen(Duration.ofSeconds(2), Duration.ofSeconds(5), leerlauf, 4, 10, 2000,
			2 * 1024 * 1024, 64L * 1024 * 1024, 1024 * 1024, 3, 30, maxPufferBytes);
	}

	/** Ein Abgleich in einem eigenen Faden (damit der Test waehrenddessen beobachten und eingreifen kann). */
	final class Lauf {
		final Thread faden;
		volatile AbgleichBericht bericht;
		volatile Throwable fehler;
		volatile long dauerMs;

		Lauf(HttpQuelle q, Sammler s) {
			faden = new Thread(() -> {
				long t0 = System.nanoTime();
				try {
					bericht = q.abgleichen(new int[] {0, 0}, s);
				} catch (Throwable t) {
					fehler = t;
				}
				dauerMs = (System.nanoTime() - t0) / 1_000_000;
			}, "test-lauf");
			faden.start();
		}

		void ende() throws InterruptedException {
			faden.join(20_000);
			assertFalse(faden.isAlive(), "Abgleich ist nicht fertig geworden");
		}
	}

	private static void warteBis(java.util.function.BooleanSupplier bedingung, String was) throws InterruptedException {
		long ende = System.nanoTime() + 15_000_000_000L;
		while (!bedingung.getAsBoolean()) {
			assertTrue(System.nanoTime() < ende, "nicht eingetreten: " + was);
			Thread.sleep(10);
		}
	}

	private static boolean ladeFadenLebt() {
		return Thread.getAllStackTraces().keySet().stream().anyMatch(t -> t.getName().equals("lodsync-laden") && t.isAlive());
	}

	private static void ladeFadenEnde() throws InterruptedException {
		warteBis(() -> !ladeFadenLebt(), "Ladefaden beendet");
	}

	/** Region mit n Chunks (lokal 0..n-1 in Reihe 0) von je {@code groesse} Bytes Nutzdaten. */
	void grosseRegion(int rx, int rz, int n, int groesse) throws IOException {
		McaBauer.Chunk[] cs = new McaBauer.Chunk[n];
		for (int i = 0; i < n; i++) {
			cs[i] = new McaBauer.Chunk(i % 32, i / 32, 1000 + i, 2, McaBauer.nutz(rx * 32 + i % 32, rz * 32 + i / 32, 1000 + i, groesse));
		}
		Path p = McaBauer.schreibe(ordner, rx, rz, cs);
		Files.setLastModifiedTime(p, FileTime.fromMillis(MTIME.addAndGet(1000)));
	}

	@Test
	void dieAntwortIstGeschlossenBevorEingespeistWird() throws Exception {
		grosseRegion(0, 0, 24, 400_000); // 9,6 MB: passt nicht in die Socket-Puffer, der Dienst muesste bei langsamem Lesen haengen
		Sammler s = new Sammler();
		CountDownLatch eingang = new CountDownLatch(1);
		CountDownLatch frei = new CountDownLatch(1);
		s.haken = c -> {
			eingang.countDown();
			frei.await();
		};
		Lauf l = new Lauf(quelle, s);
		try {
			assertTrue(eingang.await(15, TimeUnit.SECONDS), "erster Chunk kam beim Empfaenger an");
			// Der Empfaenger haengt in der ersten Einspeisung. Der Dienst darf keinen Platz mehr halten.
			warteBis(() -> dienst.offeneAntworten() == 0, "Antwort des Dienstes geschlossen");
			assertEquals(1, dienst.anzahl("/v1/lod/region/"));
			assertTrue(quelle.gepufferteBytes() >= 24 * 400_000L - 400_000L, "Region liegt im Puffer: " + quelle.gepufferteBytes());
			assertEquals(1, s.angenommen, "es wurde noch nichts weiter eingespeist");
		} finally {
			frei.countDown();
		}
		l.ende();
		assertNull(l.fehler);
		assertNull(l.bericht.abbruch, alles(l.bericht));
		assertEquals(24, s.geliefert.size());
		assertEquals(1, quelle.gemerkteRegionen());
		assertEquals(0, quelle.gepufferteBytes(), "nach der Einspeisung ist der Puffer leer");
		assertTrue(l.bericht.pufferSpitze >= 24 * 400_000L && l.bericht.pufferSpitze <= 24 * 400_000L + 1000, "Spitze " + l.bericht.pufferSpitze);
		assertTrue(l.bericht.platzNsMax > 0);
	}

	@Test
	void hoechstensEineAntwortOffenUndNurEineRegionVorgeladen() throws Exception {
		for (int i = 0; i < 4; i++) {
			grosseRegion(i, 0, 3, 30_000);
		}
		dienst.bytesProSekunde = 600_000; // jede Region braucht ca. 150 ms: ein zweiter paralleler Download wuerde sich ueberlappen
		Sammler s = new Sammler();
		CountDownLatch eingang = new CountDownLatch(1);
		CountDownLatch frei = new CountDownLatch(1);
		s.haken = c -> {
			eingang.countDown();
			frei.await();
		};
		Lauf l = new Lauf(quelle, s);
		try {
			assertTrue(eingang.await(15, TimeUnit.SECONDS));
			// Region 0 wird eingespeist (haengt), Region 1 darf vorgeladen werden, mehr nicht
			// im Puffer: die 2 noch nicht eingespeisten Chunks von Region 0 und alle 3 von Region 1
			warteBis(() -> quelle.gepufferteBytes() == 5 * 30_000L, "Region 1 vorgeladen");
			Thread.sleep(600);
			assertEquals(2, dienst.anzahl("/v1/lod/region/"), "kein unbegrenztes Vorladen: " + dienst.log());
			assertEquals(0, dienst.offeneAntworten());
			assertEquals(5 * 30_000L, quelle.gepufferteBytes(), "hoechstens zwei Regionen im Speicher (eine in Einspeisung, eine vorgeladen)");
		} finally {
			frei.countDown();
		}
		l.ende();
		assertNull(l.fehler);
		assertEquals(12, s.geliefert.size());
		assertEquals(4, quelle.gemerkteRegionen());
		assertEquals(1, dienst.hoechsteOffene(), "nie mehr als eine Antwort gleichzeitig offen");
		assertTrue(l.bericht.pufferSpitze <= 2 * 3 * 30_000L, "Spitze " + l.bericht.pufferSpitze);
		assertEquals(0, quelle.gepufferteBytes());
	}

	@Test
	void vorrangWirdUnmittelbarVorDemEinspeisenGeprueft() throws Exception {
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1001}, new int[] {2, 0, 1002});
		Sammler s = new Sammler();
		CountDownLatch eingang = new CountDownLatch(1);
		CountDownLatch frei = new CountDownLatch(1);
		s.haken = c -> {
			if (c.chunkX() == 0) {
				eingang.countDown();
				frei.await();
			}
		};
		Lauf l = new Lauf(quelle, s);
		try {
			assertTrue(eingang.await(15, TimeUnit.SECONDS));
			// Beim Laden waren alle drei Chunks willkommen; waehrend der Wartezeit sieht der Spieler Chunk 2,0 live
			s.vorrang.liveGeladen(2, 0, 5000);
		} finally {
			frei.countDown();
		}
		l.ende();
		assertNull(l.fehler);
		assertEquals(List.of("0,0", "1,0"), s.reihenfolge, "Chunk 2,0 darf nicht mehr ueberschrieben werden");
		assertEquals(1, l.bericht.chunksAbgelehnt, alles(l.bericht));
		assertEquals(2, l.bericht.chunksUebergeben);
		assertEquals(3, l.bericht.chunksGesehen);
		assertEquals(1, quelle.gemerkteRegionen(), "Region gilt trotzdem als abgeglichen");
	}

	@Test
	void puffergrenzeBrichtDieRegionSauberAbOhneWiederholungUndOhneDieNachstenZuBlockieren() throws Exception {
		McaBauer.Chunk[] gross = new McaBauer.Chunk[10];
		for (int i = 0; i < gross.length; i++) {
			gross[i] = new McaBauer.Chunk(i, 0, 1000 + i, 2, McaBauer.nutz(i, 0, 1000 + i, 5000));
		}
		Path p = McaBauer.schreibe(ordner, 0, 0, gross); // genau 50000 Bytes Nutzdaten
		Files.setLastModifiedTime(p, FileTime.fromMillis(MTIME.addAndGet(1000)));
		region(1, 0, new int[] {0, 0, 2000}, new int[] {1, 0, 2001});
		// Genau an der Grenze: geht durch
		HttpQuelle genau = neueQuelle(TOKEN, DV, mitPuffer(50_000, Duration.ofSeconds(30)));
		try {
			Sammler s = new Sammler();
			AbgleichBericht b = genau.abgleichen(new int[] {0, 0}, s);
			assertNull(b.abbruch, alles(b));
			assertEquals(0, b.regionenFehler, alles(b));
			assertEquals(12, s.geliefert.size());
			assertEquals(0, genau.gepufferteBytes());
		} finally {
			genau.schliessen();
		}
		// Ein Byte weniger erlaubt: die grosse Region scheitert, die kleine kommt
		dienst.logLeeren();
		HttpQuelle knapp = neueQuelle(TOKEN, DV, mitPuffer(49_999, Duration.ofSeconds(30)));
		try {
			Sammler s = new Sammler();
			AbgleichBericht b = knapp.abgleichen(new int[] {0, 0}, s);
			assertEquals(1, b.regionenFehler, alles(b));
			assertTrue(alles(b).contains("maxPufferBytes") && alles(b).contains("49999"), alles(b));
			assertEquals(1, dienst.anzahl("/region/0/0"), "kein Wiederholungsversuch");
			assertEquals(0, b.wiederholungen);
			assertEquals(2, s.geliefert.size(), "die kleine Region kam an");
			assertTrue(s.geliefert.containsKey("32,0") && s.geliefert.containsKey("33,0"), s.geliefert.keySet().toString());
			assertEquals(1, knapp.gemerkteRegionen(), "nur die kleine Region ist gemerkt");
			assertEquals(0, knapp.gepufferteBytes(), "verworfener Puffer ist freigegeben");
			assertTrue(b.pufferSpitze <= 49_999, "Puffer ueberschritt die Grenze nie: " + b.pufferSpitze);
			assertNull(b.abbruch, "ein Pufferfehler beendet den Lauf nicht: " + alles(b));
		} finally {
			knapp.schliessen();
		}
		// Mehr zu grosse Regionen als maxFehlerInFolge (3): sie zaehlen nicht als Netzfehler, die kleine kommt trotzdem
		for (int rx = 2; rx < 6; rx++) {
			McaBauer.Chunk[] g2 = new McaBauer.Chunk[10];
			for (int i = 0; i < g2.length; i++) {
				g2[i] = new McaBauer.Chunk(i, 0, 1000 + i, 2, McaBauer.nutz(rx * 32 + i, 0, 1000 + i, 5000));
			}
			Path q = McaBauer.schreibe(ordner, rx, 0, g2);
			Files.setLastModifiedTime(q, FileTime.fromMillis(MTIME.addAndGet(1000)));
		}
		region(9, 0, new int[] {0, 0, 3000});
		HttpQuelle viele = neueQuelle(TOKEN, DV, mitPuffer(49_999, Duration.ofSeconds(30)));
		try {
			Sammler s = new Sammler();
			AbgleichBericht b = viele.abgleichen(new int[] {0, 0}, s);
			assertEquals(5, b.regionenFehler, alles(b)); // r0, r2..r5
			assertNull(b.abbruch, alles(b));
			assertTrue(s.geliefert.containsKey("288,0"), "Region 9,0 kam an: " + s.geliefert.keySet());
		} finally {
			viele.schliessen();
		}
	}

	@Test
	void abbruchMitteImDownloadBrichtDenDownloadAb() throws Exception {
		grosseRegion(0, 0, 10, 300);
		dienst.stallNachBytes = 1000;
		dienst.stallMs = 8000;
		HttpQuelle q = neueQuelle(TOKEN, DV, mitPuffer(HttpEinstellungen.STANDARD_PUFFER, Duration.ofSeconds(30)));
		try {
			Sammler s = new Sammler();
			Lauf l = new Lauf(q, s);
			warteBis(() -> dienst.anzahl("/v1/lod/region/") == 1, "Download gestartet");
			Thread.sleep(300); // der Dienst haengt jetzt mitten im Strom
			l.faden.interrupt();
			l.ende();
			assertInstanceOf(InterruptedException.class, l.fehler, "Unterbrechung wird an den Aufrufer gegeben");
			assertTrue(l.dauerMs < 4000, "nicht die 8 s des Dienstes abgewartet: " + l.dauerMs + " ms");
			ladeFadenEnde();
			assertEquals(0, q.gepufferteBytes());
			assertEquals(0, q.gemerkteRegionen());
			assertTrue(s.geliefert.isEmpty());
		} finally {
			q.schliessen();
		}
	}

	@Test
	void stoppDesEmpfaengersWaehrendDesDownloadsBeendetDenLaufSofort() throws Exception {
		grosseRegion(0, 0, 10, 300);
		dienst.stallNachBytes = 1000;
		dienst.stallMs = 8000;
		HttpQuelle q = neueQuelle(TOKEN, DV, mitPuffer(HttpEinstellungen.STANDARD_PUFFER, Duration.ofSeconds(30)));
		try {
			Sammler s = new Sammler();
			Lauf l = new Lauf(q, s);
			warteBis(() -> dienst.anzahl("/v1/lod/region/") == 1, "Download gestartet");
			Thread.sleep(300);
			s.abbruch = true; // z. B. Welt verlassen: Empfaenger meldet weiter() == false
			l.ende();
			assertNull(l.fehler);
			assertTrue(l.bericht.gestoppt);
			assertTrue(l.dauerMs < 4000, "Download wurde abgebrochen, nicht abgewartet: " + l.dauerMs + " ms");
			ladeFadenEnde();
			assertEquals(0, q.gepufferteBytes());
			assertEquals(0, q.gemerkteRegionen());
		} finally {
			q.schliessen();
		}
	}

	@Test
	void abbruchMitteInDerEinspeisungVerwirftDenVorgeladenenPuffer() throws Exception {
		grosseRegion(0, 0, 3, 20_000);
		grosseRegion(1, 0, 3, 20_000);
		Sammler s = new Sammler();
		CountDownLatch eingang = new CountDownLatch(1);
		s.haken = c -> {
			eingang.countDown();
			new CountDownLatch(1).await(); // haengt, bis der Faden unterbrochen wird
		};
		Lauf l = new Lauf(quelle, s);
		assertTrue(eingang.await(15, TimeUnit.SECONDS));
		warteBis(() -> dienst.anzahl("/region/1/0") == 1 && dienst.offeneAntworten() == 0, "Region 1 vorgeladen");
		assertEquals(5 * 20_000L, quelle.gepufferteBytes());
		l.faden.interrupt();
		l.ende();
		assertInstanceOf(InterruptedException.class, l.fehler);
		ladeFadenEnde();
		assertEquals(0, quelle.gepufferteBytes(), "beide Puffer verworfen, kein Speicherleck");
		assertEquals(0, quelle.gemerkteRegionen());
	}

	@Test
	void stoppMitteInDerEinspeisungVerwirftBeidePuffer() throws Exception {
		grosseRegion(0, 0, 3, 20_000);
		grosseRegion(1, 0, 3, 20_000);
		Sammler s = new Sammler();
		s.antwort = ChunkEmpfaenger.Ergebnis.STOPP;
		AbgleichBericht b = abgleich(s);
		assertTrue(b.gestoppt);
		assertEquals(1, s.geliefert.size());
		ladeFadenEnde();
		assertEquals(0, quelle.gepufferteBytes());
		assertEquals(0, quelle.gemerkteRegionen());
	}

	@Test
	void zuruecksetzenWaehrendDesLaufsLaesstKeinenAltenMerkstandZurueck() throws Exception {
		// z. B. neuer Beitritt waehrend ein alter Lauf noch einspeist: er darf danach nichts mehr merken
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1001});
		Sammler s = new Sammler();
		s.haken = c -> {
			if (c.chunkX() == 0) {
				quelle.zuruecksetzen();
			}
		};
		AbgleichBericht b = abgleich(s);
		assertEquals(2, s.geliefert.size());
		assertEquals(0, quelle.gemerkteRegionen(), alles(b));
	}

	@Test
	void fehlerEinerVorgeladenenRegionBlockiertWederDieAktuelleNochDieNaechste() throws Exception {
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1001});
		region(1, 0, new int[] {0, 0, 1100});
		region(2, 0, new int[] {0, 0, 1200}, new int[] {1, 0, 1201});
		byte[] boese = kopf(32, 0, 5, Integer.MAX_VALUE, 2); // Region 1,0 liefert Unsinn, wird waehrend 0,0 eingespeist vorgeladen
		dienst.rohAntwort = pfad -> {
			if (pfad.endsWith("/1/0")) {
				return boese;
			}
			try {
				int rx = Integer.parseInt(pfad.substring(pfad.lastIndexOf('/', pfad.lastIndexOf('/') - 1) + 1, pfad.lastIndexOf('/')));
				return TestDienst.regionBody(ordner.resolve("r." + rx + ".0.mca"), 0);
			} catch (IOException e) {
				throw new RuntimeException(e);
			}
		};
		Sammler s = new Sammler();
		s.haken = c -> Thread.sleep(50); // Einspeisung dauert, der Fehler der vorgeladenen Region tritt mittendrin auf
		AbgleichBericht b = abgleich(s);
		assertEquals(1, b.regionenFehler, alles(b));
		assertTrue(alles(b).contains("Satzlaenge"), alles(b));
		assertEquals(4, s.geliefert.size(), "Regionen 0,0 und 2,0 kamen an: " + s.geliefert.keySet());
		assertEquals(2, quelle.gemerkteRegionen());
		assertNull(b.abbruch, alles(b));
		assertEquals(0, quelle.gepufferteBytes());
	}

	@Test
	void dienstFehlerEinerVorgeladenenRegionNachAllenVersuchenBlockiertDieNaechsteNicht() throws Exception {
		region(0, 0, new int[] {0, 0, 1000});
		region(1, 0, new int[] {0, 0, 1100});
		region(2, 0, new int[] {0, 0, 1200});
		dienst.fehlerBei("/v1/lod/region/1/0", 1000, 500, "0");
		Sammler s = new Sammler();
		AbgleichBericht b = abgleich(s);
		assertEquals(1, b.regionenFehler, alles(b));
		assertEquals(4, dienst.anzahl("/region/1/0"), "genau maxVersuche Anfragen");
		assertEquals(2, s.geliefert.size());
		assertEquals(2, quelle.gemerkteRegionen());
		assertNull(b.abbruch, alles(b));
	}

	@Test
	void dienstVollWaehrendVorabladenHaeltDieEinspeisungNichtAuf() throws Exception {
		McaBauer.Chunk[] cs = new McaBauer.Chunk[6];
		for (int i = 0; i < cs.length; i++) {
			cs[i] = new McaBauer.Chunk(i, 0, 1000 + i, 2, McaBauer.nutz(i, 0, 1000 + i, 100));
		}
		Path p = McaBauer.schreibe(ordner, 0, 0, cs);
		Files.setLastModifiedTime(p, FileTime.fromMillis(MTIME.addAndGet(1000)));
		region(1, 0, new int[] {0, 0, 1100});
		dienst.fehlerBei("/v1/lod/region/1/0", 2, 429, "1"); // zwei Wartezeiten von je 1 s
		Sammler s = new Sammler();
		long[] anfragenBeiChunk3 = {-1};
		s.haken = c -> {
			if (c.chunkX() == 2 && c.chunkZ() == 0) {
				anfragenBeiChunk3[0] = dienst.anzahl("/region/1/0");
			}
			if (c.chunkX() < 32) {
				Thread.sleep(300);
			}
		};
		long t0 = System.nanoTime();
		AbgleichBericht b = abgleich(s);
		long ms = (System.nanoTime() - t0) / 1_000_000;
		assertNull(b.abbruch, alles(b));
		assertEquals(0, b.regionenFehler, alles(b));
		assertEquals(7, s.geliefert.size());
		assertEquals(2, b.wiederholungen, alles(b));
		assertEquals(3, dienst.anzahl("/region/1/0"));
		assertTrue(anfragenBeiChunk3[0] >= 1, "Region 1,0 wurde schon angefragt, waehrend Region 0,0 noch eingespeist wurde: " + anfragenBeiChunk3[0]);
		assertTrue(ms < 3600, "429-Wartezeit (2 s) und Einspeisung (1,8 s) ueberlappen sich: " + ms + " ms");
		assertEquals(2, quelle.gemerkteRegionen());
	}

	@Test
	void hoechstzahlLaedtKeineRegionVorDieSieNichtMehrEinspeist() throws Exception {
		region(0, 0, new int[] {0, 0, 1000}, new int[] {1, 0, 1001}, new int[] {2, 0, 1002});
		region(1, 0, new int[] {0, 0, 1003});
		Sammler s = new Sammler();
		s.limit = 3; // genau so viel, wie Region 0,0 liefert: Vorladen waere umsonst
		s.haken = c -> Thread.sleep(100); // genug Zeit, damit ein (unerwuenschtes) Vorladen sichtbar wuerde
		AbgleichBericht b = abgleich(s);
		assertEquals(3, s.geliefert.size());
		assertEquals(0, dienst.anzahl("/region/1/0"), dienst.log().toString());
		assertEquals(1, quelle.gemerkteRegionen(), "Region 0,0 ist vollstaendig eingespeist und gemerkt: " + alles(b));
	}

	// ---- Stand-Pruefung -----------------------------------------------------------------------------

	@Test
	void standMitFehlendenOderUnsinnigenFeldernWirdAlsProtokollfehlerAbgelehnt() {
		String ok = "{\"generation\":3,\"mc_version\":\"26.2\",\"data_version\":4321,\"regionen\":[{\"x\":0,\"z\":-1,\"tag\":\"abc\",\"chunks\":5}]}";
		assertDoesNotThrow(() -> HttpQuelle.standLesen(ok));
		String[] kaputt = {
			"", "[]", "null", "{}", "{\"generation\":1}",
			"{\"generation\":1,\"data_version\":\"x\",\"regionen\":[]}",
			"{\"generation\":1,\"data_version\":1,\"regionen\":[{\"x\":0,\"z\":0,\"tag\":\"a\"}]}",
			"{\"generation\":1,\"data_version\":1,\"regionen\":[{\"x\":0.5,\"z\":0,\"tag\":\"a\",\"chunks\":1}]}",
			"{\"generation\":1,\"data_version\":1,\"regionen\":[{\"x\":0,\"z\":0,\"tag\":\"a\",\"chunks\":5000}]}",
			"{\"generation\":1,\"data_version\":1,\"regionen\":[{\"x\":0,\"z\":0,\"tag\":\"a\",\"chunks\":-1}]}",
			"{\"generation\":1,\"data_version\":1,\"regionen\":[{\"x\":99999999999,\"z\":0,\"tag\":\"a\",\"chunks\":1}]}",
			"{\"generation\":1,\"data_version\":1,\"regionen\":[{\"x\":0,\"z\":0,\"tag\":\"a\",\"chunks\":1},{\"x\":0,\"z\":0,\"tag\":\"b\",\"chunks\":1}]}",
			"{\"generation\":1,\"data_version\":1,\"regionen\":[{\"x\":0,\"z\":0,\"tag\":\"" + "t".repeat(300) + "\",\"chunks\":1}]}",
			"{\"generation\":1,\"data_version\":1,\"regionen\":{}}",
		};
		for (String k : kaputt) {
			assertThrows(RegionStrom.ProtokollFehler.class, () -> HttpQuelle.standLesen(k), k);
		}
	}

	@Test
	void tagDarfAuchEineZahlSein() throws Exception {
		HttpQuelle.Stand s = HttpQuelle.standLesen("{\"generation\":1,\"data_version\":1,\"regionen\":[{\"x\":0,\"z\":0,\"tag\":17,\"chunks\":1}]}");
		assertEquals("17", s.regionen().get(0).tag());
		assertEquals("?", s.mcVersion());
	}

	private static void assertDoesNotThrow(org.junit.jupiter.api.function.Executable e) {
		org.junit.jupiter.api.Assertions.assertDoesNotThrow(e);
	}

	private static byte[] cat(byte[]... teile) {
		ByteArrayOutputStream b = new ByteArrayOutputStream();
		for (byte[] t : teile) {
			b.writeBytes(t);
		}
		return b.toByteArray();
	}
}
