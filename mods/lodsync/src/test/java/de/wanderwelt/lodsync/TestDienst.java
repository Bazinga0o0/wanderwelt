package de.wanderwelt.lodsync;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import java.io.ByteArrayOutputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.nio.file.DirectoryStream;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Function;

/**
 * Kleiner Dienst nach dem Vertrag "Protokoll HTTP-Stufe" (nur fuer Tests und Versuche), bedient aus
 * einem Ordner mit .mca-Dateien (liest bei jeder Anfrage neu, Aenderungen sind also sofort sichtbar).
 * Kann Fehler simulieren: 429/5xx mit Retry-After, abgeschnittene und stockende Antworten,
 * beliebige Rohantworten (boesartige Dienste).
 */
public final class TestDienst implements AutoCloseable {
	private final Path ordner;
	private final String token;
	private final HttpServer server;
	private final List<String> log = Collections.synchronizedList(new ArrayList<>());
	private final ConcurrentHashMap<String, AtomicInteger> fehlerVorrat = new ConcurrentHashMap<>();
	private final ConcurrentHashMap<String, String> fehlerRetryAfter = new ConcurrentHashMap<>();
	private final ConcurrentHashMap<String, Integer> fehlerStatus = new ConcurrentHashMap<>();
	private final ConcurrentHashMap<String, AtomicInteger> abschneidenVorrat = new ConcurrentHashMap<>();
	/** Regionsantworten, die gerade offen sind (Kopf gesendet, Rumpf noch nicht fertig geschrieben), und deren Hoechstzahl. */
	private final AtomicInteger offen = new AtomicInteger();
	private final AtomicInteger offenMax = new AtomicInteger();

	public volatile int dataVersion;
	public volatile String mcVersion = "26.2";
	/** Wenn gesetzt, wird diese Generation gemeldet, sonst die juengste Aenderungszeit (Sekunden). */
	public volatile Long generation;
	/** Wenn gesetzt, wird diese Epoche in /stand gemeldet (sonst fehlt das Feld wie bei aelteren Diensten). */
	public volatile String epoche;
	/** Ersetzt den Rumpf der Regionsantwort (Pfad ohne Query -> Bytes), z. B. fuer boesartige Antworten. */
	public volatile Function<String, byte[]> rohAntwort;
	/** Nach so vielen Bytes der Regionsantwort {@link #stallMs} lang nichts mehr senden (-1 = aus). */
	public volatile int stallNachBytes = -1;
	public volatile long stallMs;
	/** Simulierte Bandbreite je Regionsantwort in Bytes pro Sekunde (0 = unbegrenzt). */
	public volatile long bytesProSekunde;

	public TestDienst(Path ordner, String token, int dataVersion) throws IOException {
		this(ordner, token, dataVersion, 0);
	}

	public TestDienst(Path ordner, String token, int dataVersion, int port) throws IOException {
		this.ordner = ordner;
		this.token = token;
		this.dataVersion = dataVersion;
		this.server = HttpServer.create(new InetSocketAddress(InetAddress.getLoopbackAddress(), port), 0);
		server.setExecutor(Executors.newFixedThreadPool(4, r -> {
			Thread t = new Thread(r, "testdienst");
			t.setDaemon(true);
			return t;
		}));
		server.createContext("/", this::behandeln);
	}

	/** Startet den Dienst und gibt ihn zurueck. */
	public TestDienst start() {
		server.start();
		return this;
	}

	public int port() {
		return server.getAddress().getPort();
	}

	public String url() {
		return "http://127.0.0.1:" + port();
	}

	@Override
	public void close() {
		server.stop(0);
	}

	/** Die naechsten {@code anzahl} Anfragen, deren Pfad mit {@code praefix} beginnt, beantwortet der Dienst mit {@code status}. */
	public void fehlerBei(String praefix, int anzahl, int status, String retryAfter) {
		fehlerVorrat.put(praefix, new AtomicInteger(anzahl));
		fehlerStatus.put(praefix, status);
		if (retryAfter != null) {
			fehlerRetryAfter.put(praefix, retryAfter);
		}
	}

	/** Die naechsten {@code anzahl} Regionsantworten werden nach der Haelfte abgebrochen (Verbindung bricht). */
	public void abschneiden(int anzahl) {
		abschneidenVorrat.put("region", new AtomicInteger(anzahl));
	}

	/** Zahl der Regionsantworten, die jetzt offen sind: der Dienst haelt dafuer einen Platz, bis der Client alles gelesen hat. */
	public int offeneAntworten() {
		return offen.get();
	}

	/** Hoechste Zahl gleichzeitig offener Regionsantworten seit dem Start. */
	public int hoechsteOffene() {
		return offenMax.get();
	}

	public List<String> log() {
		synchronized (log) {
			return new ArrayList<>(log);
		}
	}

	public void logLeeren() {
		log.clear();
	}

	/** Anzahl protokollierter Anfragen, deren Text {@code teil} enthaelt. */
	public long anzahl(String teil) {
		return log().stream().filter(s -> s.contains(teil)).count();
	}

	// -------------------------------------------------------------------------------------------

	private void behandeln(HttpExchange ex) throws IOException {
		String pfad = ex.getRequestURI().getPath();
		String query = ex.getRequestURI().getRawQuery();
		String auth = ex.getRequestHeaders().getFirst("Authorization");
		String anfrage = ex.getRequestMethod() + " " + pfad + (query == null ? "" : "?" + query);
		try {
			if (token != null && !("Bearer " + token).equals(auth)) {
				log.add(anfrage + " -> 401");
				leer(ex, 401, null);
				return;
			}
			for (var e : fehlerVorrat.entrySet()) {
				if (pfad.startsWith(e.getKey()) && e.getValue().getAndDecrement() > 0) {
					int status = fehlerStatus.get(e.getKey());
					log.add(anfrage + " -> " + status);
					leer(ex, status, fehlerRetryAfter.get(e.getKey()));
					return;
				}
			}
			if (pfad.equals("/v1/lod/stand")) {
				byte[] json = stand().getBytes(StandardCharsets.UTF_8);
				log.add(anfrage + " -> 200");
				ex.getResponseHeaders().add("Content-Type", "application/json");
				ex.sendResponseHeaders(200, json.length);
				try (OutputStream o = ex.getResponseBody()) {
					o.write(json);
				}
				return;
			}
			if (pfad.startsWith("/v1/lod/region/")) {
				region(ex, pfad, query, anfrage);
				return;
			}
			log.add(anfrage + " -> 404");
			leer(ex, 404, null);
		} catch (IOException | RuntimeException e) {
			log.add(anfrage + " -> Abbruch " + e.getClass().getSimpleName());
			ex.close();
		}
	}

	private static void leer(HttpExchange ex, int status, String retryAfter) throws IOException {
		if (retryAfter != null) {
			ex.getResponseHeaders().add("Retry-After", retryAfter);
		}
		ex.sendResponseHeaders(status, -1);
		ex.close();
	}

	private String stand() throws IOException {
		StringBuilder sb = new StringBuilder();
		long neueste = 0;
		boolean erste = true;
		try (DirectoryStream<Path> ds = Files.newDirectoryStream(ordner, "r.*.*.mca")) {
			List<Path> liste = new ArrayList<>();
			ds.forEach(liste::add);
			Collections.sort(liste);
			for (Path p : liste) {
				int[] r = RegionDatei.regionAusName(p.getFileName().toString());
				if (r == null) {
					continue;
				}
				RegionDatei d = RegionDatei.kopfLesen(p);
				int n = 0;
				for (int i = 0; i < 1024; i++) {
					if (d.vorhanden(i & 31, i >> 5)) {
						n++;
					}
				}
				if (n == 0) {
					continue;
				}
				long mod = Files.getLastModifiedTime(p).toMillis();
				neueste = Math.max(neueste, mod / 1000);
				if (!erste) {
					sb.append(',');
				}
				erste = false;
				sb.append("{\"x\":").append(r[0]).append(",\"z\":").append(r[1]).append(",\"tag\":\"")
					.append(Files.size(p)).append('-').append(mod).append("\",\"chunks\":").append(n).append('}');
			}
		}
		long gen = generation != null ? generation : neueste;
		String ep = epoche == null ? "" : ",\"epoche\":\"" + epoche + "\"";
		return "{\"generation\":" + gen + ep + ",\"mc_version\":\"" + mcVersion + "\",\"data_version\":" + dataVersion
			+ ",\"regionen\":[" + sb + "]}";
	}

	private void region(HttpExchange ex, String pfad, String query, String anfrage) throws IOException {
		String[] t = pfad.substring("/v1/lod/region/".length()).split("/");
		int rx;
		int rz;
		try {
			rx = Integer.parseInt(t[0]);
			rz = Integer.parseInt(t[1]);
		} catch (RuntimeException e) {
			log.add(anfrage + " -> 400");
			leer(ex, 400, null);
			return;
		}
		long since = 0;
		if (query != null && query.startsWith("since=")) {
			since = Long.parseLong(query.substring(6));
		}
		byte[] body;
		Function<String, byte[]> roh = rohAntwort;
		if (roh != null) {
			body = roh.apply(pfad);
		} else {
			Path datei = ordner.resolve("r." + rx + "." + rz + ".mca");
			if (!Files.isRegularFile(datei)) {
				log.add(anfrage + " -> 404");
				leer(ex, 404, null);
				return;
			}
			body = regionBody(datei, since);
		}
		AtomicInteger abs = abschneidenVorrat.get("region");
		boolean abschneiden = abs != null && abs.getAndDecrement() > 0 && body.length > 1;
		log.add(anfrage + " -> 200 (" + body.length + " Bytes" + (abschneiden ? ", abgeschnitten" : "") + ")");
		ex.getResponseHeaders().add("Content-Type", "application/octet-stream");
		ex.getResponseHeaders().add("X-Lod-Generation", "1");
		ex.sendResponseHeaders(200, body.length);
		offenMax.accumulateAndGet(offen.incrementAndGet(), Math::max);
		try {
			OutputStream o = ex.getResponseBody();
			int stall = stallNachBytes;
			int ende = abschneiden ? body.length / 2 : body.length;
			int pos = 0;
			while (pos < ende) {
				int n = Math.min(32 * 1024, ende - pos);
				if (stall >= 0 && pos <= stall && pos + n > stall) {
					n = stall - pos;
					if (n == 0) {
						o.flush();
						sleep(stallMs);
						stall = -1;
						continue;
					}
				}
				o.write(body, pos, n);
				pos += n;
				o.flush();
				long bps = bytesProSekunde;
				if (bps > 0) {
					sleep(n * 1000L / bps);
				}
			}
			if (abschneiden) {
				ex.close(); // weniger Bytes als angekuendigt: der Client sieht die Verbindung abbrechen
			} else {
				o.close();
			}
		} finally {
			offen.decrementAndGet();
		}
	}

	private static void sleep(long ms) {
		try {
			Thread.sleep(ms);
		} catch (InterruptedException e) {
			Thread.currentThread().interrupt();
		}
	}

	/** Binaerstrom nach dem Vertrag: alle Chunks der Region mit {@code zeit > since}. */
	static byte[] regionBody(Path datei, long since) throws IOException {
		RegionDatei r = RegionDatei.kopfLesen(datei);
		ByteArrayOutputStream bos = new ByteArrayOutputStream();
		DataOutputStream out = new DataOutputStream(bos);
		for (int z = 0; z < 32; z++) {
			for (int x = 0; x < 32; x++) {
				if (!r.vorhanden(x, z) || (r.zeit(x, z) & 0xFFFFFFFFL) <= since) {
					continue;
				}
				RegionDatei.Roh roh = r.chunkLesen(x, z);
				if (roh == null) {
					continue;
				}
				out.writeInt(r.regionX * 32 + x);
				out.writeInt(r.regionZ * 32 + z);
				out.writeInt(r.zeit(x, z));
				out.writeInt(roh.daten().length + 1);
				out.writeByte(roh.version());
				out.write(roh.daten());
			}
		}
		return bos.toByteArray();
	}
}
