package de.wanderwelt.lodsync;

import com.google.gson.JsonArray;
import com.google.gson.JsonElement;
import com.google.gson.JsonObject;
import com.google.gson.JsonParseException;
import com.google.gson.JsonParser;
import java.io.BufferedInputStream;
import java.io.FilterInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.net.http.HttpTimeoutException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.Iterator;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.CancellationException;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicLong;

/**
 * HTTP-Quelle nach dem Vertrag "Protokoll HTTP-Stufe": {@code GET /v1/lod/stand} und je Region
 * {@code GET /v1/lod/region/{x}/{z}?since=...}, Auth per {@code Authorization: Bearer}.
 * Reines Java (kein Minecraft), mit {@link java.net.http.HttpClient}.
 *
 * <h2>Logik des Abgleichs</h2>
 * <ol>
 * <li>/stand holen. {@code data_version} ungleich der des Clients: Abbruch ohne Chunks, Meldung.
 * Aendert sich {@code epoche} (neue Welt, Zurueckholen, Dienst neu gestartet) oder faellt {@code generation}
 * gegenueber dem letzten Abgleich, wird der Merkstand verworfen. {@code generation} steigt mit jedem
 * Zwischenstand des Hosts und ist allein kein Grund zum Verwerfen (sonst wuerde jeder Zwischenstand alles
 * neu laden).</li>
 * <li>Regionen nach Abstand zur Spielerposition ordnen (naechste zuerst).</li>
 * <li>Region ueberspringen, wenn ihr {@code tag} dem gemerkten entspricht (oder sie leer ist).</li>
 * <li>Sonst {@code since} = gemerkter Wert der Region (0 beim ersten Mal) anfragen und den Strom
 * parsen. Nur wenn die Region sauber zu Ende gelesen wurde und kein Chunk fehlgeschlagen ist,
 * wird {@code tag} gemerkt und {@code since} auf (hoechster gesehener Zeitstempel - 1) gesetzt.
 * Das "-1" verhindert, dass eine Aenderung in derselben Sekunde wie der juengste gesehene Chunk
 * verloren geht; schon eingespeiste Staende erkennt die Vorrangregel wieder.</li>
 * </ol>
 *
 * <h2>Download und Einspeisung sind entkoppelt</h2>
 * Eine Region wird zuerst zuegig <b>ganz</b> abgeholt (Strom lesen, Saetze streamend parsen und pruefen, die
 * Nutzdaten als {@code byte[]} im Speicher halten) und die Antwort danach sofort geschlossen: der Dienstplatz
 * (Grenzen gesamt und je Konto im Dienst) ist so nur Sekunden belegt statt so lange, wie DH die Chunks in seinem
 * Tempo (Drosselung) annimmt. Erst dann speist der aufrufende Faden die Chunks ein. Waehrend er das tut, laedt ein
 * einziger Hilfsfaden hoechstens die <em>naechste</em> Region vor: es sind nie mehr als eine Region in der
 * Einspeisung und eine vorgeladene (bzw. in Ladung) im Speicher, und nie mehr als eine Antwort offen. Je Region
 * gilt eine Obergrenze fuer gepufferte Bytes ({@link HttpEinstellungen#maxPufferBytes()}); darueber scheitert
 * die Region sauber (ohne Wiederholung), die uebrigen laufen weiter. Die Vorrangregel wird unmittelbar vor
 * jedem Einspeisen noch einmal geprueft (ein Chunk, der waehrend der Wartezeit live gesehen wurde, wird nicht
 * ueberschrieben). Abbruch (Stopp, Levelwechsel, Unterbrechung) bricht den laufenden Download ab und verwirft
 * die Puffer.
 *
 * <p>Annahme: der Zeitstempel eines Chunks waechst nur, wenn sich sein Inhalt aendert (auch bei
 * einem neu zusammengesetzten Stand). {@code since} stammt ausschliesslich aus den Zeitstempeln
 * des Dienstes, nie aus der Uhr des Clients.
 */
public final class HttpQuelle implements ChunkQuelle {
	/** Token abgelehnt (401/403). Nicht wiederholen, Lauf beenden. */
	static final class AuthFehler extends IOException {
		private static final long serialVersionUID = 1L;

		AuthFehler(String message) {
			super(message);
		}
	}

	/** Voruebergehender Fehler (Netz, 429, 5xx). Wiederholen, optional nach {@code Retry-After}. */
	static final class WiederholbarFehler extends IOException {
		private static final long serialVersionUID = 1L;
		final long retryAfterMs;
		/** HTTP 429: der Dienst ist voll; warten, nicht aufgeben (eigenes Versuchsbudget). */
		final boolean dienstVoll;

		WiederholbarFehler(String message, long retryAfterMs) {
			this(message, retryAfterMs, false);
		}

		WiederholbarFehler(String message, long retryAfterMs, boolean dienstVoll) {
			super(message);
			this.retryAfterMs = retryAfterMs;
			this.dienstVoll = dienstVoll;
		}
	}

	/** Eine Region aus {@code /v1/lod/stand}. */
	record RegionInfo(int x, int z, String tag, int chunks) {
	}

	/** Antwort von {@code /v1/lod/stand}. */
	record Stand(long generation, String epoche, String mcVersion, int dataVersion, List<RegionInfo> regionen) {
	}

	private record Gemerkt(String tag, long since) {
	}

	private interface Versuch<T> {
		T lauf() throws IOException, InterruptedException;
	}

	private static final int MAX_REGIONEN = 200_000;

	private final String basis;
	private final String token;
	/** Zusaetzliche Kopfzeilen je Anfrage (Starter-Weiterleiter: Geheimnis und Serveradresse); sonst leer. */
	private final Map<String, String> zusatzKopf;
	/** Text bei 401/403 (abhaengig davon, wer die Anmeldung prueft): Meldung und Hinweis. */
	private final String authText;
	private final String authHinweis;
	private final int clientDataVersion;
	private final HttpEinstellungen cfg;
	private final HttpClient client;
	private final ScheduledExecutorService waechter;
	private final boolean unverschluesselt;

	private final Map<Long, Gemerkt> gemerkt = new HashMap<>();
	private Long gemerkteGeneration;
	private String gemerkteEpoche;
	/** Wird bei jedem Verwerfen des Merkstands erhoeht: ein laufender Abgleich merkt danach nichts mehr. */
	private long verlauf;

	/** Zurzeit im Speicher gepufferte Nutzbytes (alle Regionen) und deren Spitze seit dem Start des Abgleichs. */
	private final AtomicLong gepuffert = new AtomicLong();
	private final AtomicLong pufferSpitze = new AtomicLong();

	public HttpQuelle(URI basisUri, String token, int clientDataVersion, HttpEinstellungen cfg) {
		this(basisUri, token, clientDataVersion, cfg, Map.of(), "Token vom Dienst abgelehnt", "Token in wanderwelt-lodsync.json pruefen");
	}

	/**
	 * Wie oben, mit zusaetzlichen Kopfzeilen (der Starter-Weiterleiter verlangt {@code X-Wanderwelt-Token} und
	 * {@code X-Wanderwelt-Server} statt eines Bearer-Tokens) und den Texten fuer eine abgelehnte Anmeldung (401/403).
	 */
	HttpQuelle(URI basisUri, String token, int clientDataVersion, HttpEinstellungen cfg, Map<String, String> zusatzKopf,
		String authText, String authHinweis) {
		this.zusatzKopf = Map.copyOf(zusatzKopf);
		this.authText = authText;
		this.authHinweis = authHinweis;
		String b = basisUri.toString();
		while (b.endsWith("/")) {
			b = b.substring(0, b.length() - 1);
		}
		this.basis = b;
		this.token = token == null ? "" : token;
		this.clientDataVersion = clientDataVersion;
		this.cfg = cfg;
		String host = basisUri.getHost() == null ? "" : basisUri.getHost().toLowerCase(Locale.ROOT);
		boolean lokal = host.equals("localhost") || host.startsWith("127.") || host.equals("[::1]") || host.equals("::1");
		this.unverschluesselt = "http".equalsIgnoreCase(basisUri.getScheme()) && !lokal;
		// HTTP/1.1 festgelegt: kein h2c-Upgrade-Versuch; Umleitungen nicht folgen (Token bleibt beim Dienst)
		this.client = HttpClient.newBuilder()
			.version(HttpClient.Version.HTTP_1_1)
			.connectTimeout(cfg.verbindung())
			.followRedirects(HttpClient.Redirect.NEVER)
			.build();
		this.waechter = Executors.newSingleThreadScheduledExecutor(r -> {
			Thread t = new Thread(r, "lodsync-waechter");
			t.setDaemon(true);
			return t;
		});
	}

	@Override
	public String beschreibung() {
		URI u = URI.create(basis);
		return "http " + u.getScheme() + "://" + u.getHost() + (u.getPort() >= 0 ? ":" + u.getPort() : "")
			+ (u.getRawPath() == null ? "" : u.getRawPath());
	}

	@Override
	public synchronized void zuruecksetzen() {
		verlauf++;
		gemerkt.clear();
		gemerkteGeneration = null;
		gemerkteEpoche = null;
	}

	/** Beendet Hintergrundfaeden (nur fuer Tests und sauberes Herunterfahren). */
	public void schliessen() {
		waechter.shutdownNow();
		client.shutdownNow();
	}

	/** Zurzeit gepufferte Nutzbytes (Tests): nach einem Abgleich, auch nach Abbruch, muss das 0 sein. */
	long gepufferteBytes() {
		return gepuffert.get();
	}

	/** Anzahl der gemerkten Regionen (Tests). */
	synchronized int gemerkteRegionen() {
		return gemerkt.size();
	}

	// ---------------------------------------------------------------------------------------------

	@Override
	public AbgleichBericht abgleichen(int[] mitte, ChunkEmpfaenger empfaenger) throws InterruptedException {
		AbgleichBericht b = new AbgleichBericht();
		if (unverschluesselt && !token.isEmpty()) {
			b.meldungen.add("Warnung: das Token geht ueber unverschluesseltes HTTP an einen nicht lokalen Rechner");
		}
		Stand stand;
		try {
			stand = versuchen("Stand", b, () -> standHolen(b));
		} catch (AuthFehler e) {
			b.abbruch = e.getMessage();
			return b;
		} catch (IOException e) {
			b.abbruch = "Stand nicht abrufbar: " + e.getMessage();
			return b;
		}
		b.regionenGesamt = stand.regionen().size();
		if (stand.dataVersion() != clientDataVersion) {
			b.datenversionFalsch = true;
			b.abbruch = "Datenversion des Dienstes " + stand.dataVersion() + " (MC " + stand.mcVersion()
				+ ") passt nicht zum Client (" + clientDataVersion + "): es werden keine Chunks eingespeist";
			return b;
		}
		long meinVerlauf;
		synchronized (this) {
			boolean neuerVerlauf = false;
			if (gemerkteEpoche != null && !gemerkteEpoche.equals(stand.epoche())) {
				neuerVerlauf = true;
				// neue Welt, Zurueckholen eines aelteren Standes oder Dienst neu gestartet: since und tag aus dem
				// vorigen Stand gelten nicht mehr (Zeitstempel koennen kleiner sein als since)
				b.meldungen.add("Stand des Dienstes ist nicht mehr der gleiche Verlauf (Epoche " + gemerkteEpoche
					+ " -> " + stand.epoche() + "): Merkstand verworfen, alles wird neu geholt");
				gemerkt.clear();
			} else if (gemerkteGeneration != null && stand.generation() < gemerkteGeneration) {
				neuerVerlauf = true;
				b.meldungen.add("Generation ging von " + gemerkteGeneration + " auf " + stand.generation()
					+ " zurueck: Merkstand verworfen, alles wird neu geholt");
				gemerkt.clear();
			}
			gemerkteGeneration = stand.generation();
			gemerkteEpoche = stand.epoche();
			if (neuerVerlauf) {
				verlauf++;
				empfaenger.neuerVerlauf();
			}
			meinVerlauf = verlauf;
		}

		List<RegionInfo> reihe = new ArrayList<>(stand.regionen());
		reihe.sort(Comparator.<RegionInfo>comparingLong(r -> randAbstand(r, mitte)).thenComparingLong(r -> mittenAbstand(r, mitte)));
		pufferSpitze.set(0);
		ExecutorService lader = Executors.newSingleThreadExecutor(r -> {
			Thread t = new Thread(r, "lodsync-laden");
			t.setDaemon(true);
			return t;
		});
		Iterator<RegionInfo> it = reihe.iterator();
		Laden aktuell = null; // wird gerade geladen oder liegt fertig im Puffer
		Laden vorab = null; // waehrend der Einspeisung der aktuellen vorgeladen
		try {
			aktuell = naechsteLaden(it, empfaenger, b, lader);
			int fehlerInFolge = 0;
			while (aktuell != null) {
				if (Thread.interrupted()) {
					throw new InterruptedException();
				}
				if (!empfaenger.weiter()) {
					b.gestoppt = true;
					break;
				}
				Geholt g = aktuell.warten(empfaenger);
				if (g == null) {
					b.gestoppt = true;
					break;
				}
				aktuell = null;
				try {
					b.uebernehmen(g.bericht);
					RegionInfo r = g.region;
					if (g.fehler instanceof AuthFehler) {
						b.regionenFehler++;
						b.abbruch = g.fehler.getMessage();
						break;
					}
					// Die Antwort der aktuellen Region ist zu; jetzt die naechste vorladen, waehrend diese eingespeist wird.
					// Nicht, wenn die Hoechstzahl ohnehin in dieser Region erreicht wird (dann waere das Laden umsonst).
					if (g.fehler != null || empfaenger.platz() > g.anzahl()) {
						vorab = naechsteLaden(it, empfaenger, b, lader);
					}
					if (g.fehler == null) {
						boolean vollstaendig = einspeisen(g, empfaenger, b);
						b.regionenGeholt++;
						fehlerInFolge = 0;
						if (vollstaendig) {
							synchronized (this) {
								if (verlauf == meinVerlauf) {
									long neu = g.erg.maxZeit >= 0 ? Math.max(g.since, g.erg.maxZeit - 1) : g.since;
									gemerkt.put(key(r.x(), r.z()), new Gemerkt(r.tag(), neu));
								}
							}
						} else if (!b.gestoppt) {
							b.meldungen.add("Region " + r.x() + "," + r.z() + " nicht vollstaendig abgeglichen, wird beim naechsten Mal erneut geholt");
						}
					} else if (g.fehler instanceof RegionStrom.ProtokollFehler) {
						b.regionenFehler++;
						b.meldungen.add("Region " + r.x() + "," + r.z() + ": ungueltige Antwort: " + g.fehler.getMessage());
					} else if (g.fehler instanceof PufferUeberlauf) {
						b.regionenFehler++;
						b.meldungen.add(g.fehler.getMessage());
					} else {
						b.regionenFehler++;
						fehlerInFolge++;
						b.meldungen.add("Region " + r.x() + "," + r.z() + ": " + g.fehler.getMessage());
						if (fehlerInFolge >= cfg.maxFehlerInFolge()) {
							b.abbruch = fehlerInFolge + " Regionen in Folge fehlgeschlagen, Lauf beendet (zuletzt: " + g.fehler.getMessage() + ")";
							break;
						}
					}
					if (b.gestoppt) {
						break;
					}
				} finally {
					g.freigeben();
				}
				aktuell = vorab;
				vorab = null;
			}
		} finally {
			// Abbruch oder Ende: laufende Downloads abbrechen, Puffer verwerfen, Hilfsfaden beenden
			if (aktuell != null) {
				aktuell.abbrechen();
			}
			if (vorab != null) {
				vorab.abbrechen();
			}
			lader.shutdownNow();
			b.pufferSpitze = pufferSpitze.get();
		}
		return b;
	}

	/** Naechste Region, die geladen werden muss (unveraenderte werden uebersprungen); startet ihren Download. Null: keine mehr. */
	private Laden naechsteLaden(Iterator<RegionInfo> it, ChunkEmpfaenger empfaenger, AbgleichBericht b, ExecutorService lader) {
		while (it.hasNext()) {
			RegionInfo r = it.next();
			Gemerkt g;
			synchronized (this) {
				g = gemerkt.get(key(r.x(), r.z()));
			}
			if (r.chunks() == 0 || (g != null && g.tag().equals(r.tag()))) {
				b.regionenUebersprungen++;
				continue;
			}
			Laden l = new Laden(r, g == null ? 0 : g.since());
			l.future = lader.submit(() -> laden(l, empfaenger));
			return l;
		}
		return null;
	}

	/**
	 * Speist die gepufferten Saetze einer Region ein (Faden des Aufrufers). Wahr, wenn alle verarbeitet wurden und
	 * keiner fehlschlug; falsch bei Stopp (dann {@code b.gestoppt}) oder wenn der Empfaenger einen Fehler meldete.
	 * Die Vorrangregel wird unmittelbar vor jedem Satz erneut gefragt.
	 */
	private boolean einspeisen(Geholt g, ChunkEmpfaenger empfaenger, AbgleichBericht b) throws InterruptedException {
		boolean sauber = true;
		QuellChunk c;
		while ((c = g.naechster()) != null) {
			if (Thread.interrupted()) {
				throw new InterruptedException();
			}
			if (!empfaenger.weiter()) {
				b.gestoppt = true;
				return false;
			}
			if (!empfaenger.interessiert(c.chunkX(), c.chunkZ(), c.zeit())) {
				b.chunksAbgelehnt++; // inzwischen live gesehen oder schon eingespeist
				continue;
			}
			b.chunksUebergeben++;
			ChunkEmpfaenger.Ergebnis e = empfaenger.annehmen(c);
			if (e == ChunkEmpfaenger.Ergebnis.STOPP) {
				b.gestoppt = true;
				return false;
			}
			if (e == ChunkEmpfaenger.Ergebnis.FEHLER) {
				sauber = false;
			}
		}
		return sauber;
	}

	/** Abstand (Chunks, quadriert) von der Spielerposition zum Rechteck der Region. */
	private static long randAbstand(RegionInfo r, int[] mitte) {
		long x0 = r.x() * 32L;
		long z0 = r.z() * 32L;
		long dx = Math.max(0, Math.max(x0 - mitte[0], mitte[0] - (x0 + 31)));
		long dz = Math.max(0, Math.max(z0 - mitte[1], mitte[1] - (z0 + 31)));
		return dx * dx + dz * dz;
	}

	private static long mittenAbstand(RegionInfo r, int[] mitte) {
		long dx = r.x() * 32L + 16 - mitte[0];
		long dz = r.z() * 32L + 16 - mitte[1];
		return dx * dx + dz * dz;
	}

	private static long key(int x, int z) {
		return ((long) x << 32) | (z & 0xFFFFFFFFL);
	}

	// ---------------------------------------------------------------------------------------------

	private Stand standHolen(AbgleichBericht b) throws IOException, InterruptedException {
		HttpResponse<InputStream> r = senden("/v1/lod/stand", b);
		try (InputStream in = r.body()) {
			byte[] roh = in.readNBytes(cfg.maxStandBytes() + 1);
			if (roh.length > cfg.maxStandBytes()) {
				throw new RegionStrom.ProtokollFehler("Stand groesser als " + cfg.maxStandBytes() + " Bytes");
			}
			b.bytes += roh.length;
			return standLesen(new String(roh, StandardCharsets.UTF_8));
		}
	}

	/** Parst und prueft die Antwort von /v1/lod/stand. */
	static Stand standLesen(String json) throws IOException {
		try {
			JsonObject o = JsonParser.parseString(json).getAsJsonObject();
			long generation = pflicht(o, "generation").getAsBigDecimal().longValueExact();
			int dataVersion = pflicht(o, "data_version").getAsBigDecimal().intValueExact();
			// Epoche: optional (aeltere Dienste kennen sie nicht), String oder Zahl, hoechstens 128 Zeichen
			String epoche = "";
			if (o.has("epoche") && !o.get("epoche").isJsonNull()) {
				epoche = o.get("epoche").getAsString();
				if (epoche.length() > 128) {
					throw new RegionStrom.ProtokollFehler("epoche zu lang");
				}
			}
			String mc = o.has("mc_version") && o.get("mc_version").isJsonPrimitive() ? o.get("mc_version").getAsString() : "?";
			JsonArray arr = pflicht(o, "regionen").getAsJsonArray();
			if (arr.size() > MAX_REGIONEN) {
				throw new RegionStrom.ProtokollFehler("zu viele Regionen im Stand: " + arr.size());
			}
			List<RegionInfo> liste = new ArrayList<>(arr.size());
			java.util.Set<Long> doppelt = new java.util.HashSet<>();
			for (JsonElement e : arr) {
				JsonObject ro = e.getAsJsonObject();
				int x = pflicht(ro, "x").getAsBigDecimal().intValueExact();
				int z = pflicht(ro, "z").getAsBigDecimal().intValueExact();
				String tag = pflicht(ro, "tag").getAsString();
				int chunks = pflicht(ro, "chunks").getAsBigDecimal().intValueExact();
				if (tag.length() > 256) {
					throw new RegionStrom.ProtokollFehler("tag der Region " + x + "," + z + " zu lang");
				}
				if (chunks < 0 || chunks > 1024) {
					throw new RegionStrom.ProtokollFehler("chunks=" + chunks + " in Region " + x + "," + z + " unplausibel");
				}
				if (!doppelt.add(key(x, z))) {
					throw new RegionStrom.ProtokollFehler("Region " + x + "," + z + " doppelt im Stand");
				}
				liste.add(new RegionInfo(x, z, tag, chunks));
			}
			return new Stand(generation, epoche, mc, dataVersion, liste);
		} catch (RegionStrom.ProtokollFehler e) {
			throw e;
		} catch (JsonParseException | IllegalStateException | UnsupportedOperationException | ArithmeticException
			| NumberFormatException e) {
			throw new RegionStrom.ProtokollFehler("Stand nicht lesbar: " + e.getClass().getSimpleName());
		}
	}

	private static JsonElement pflicht(JsonObject o, String name) throws RegionStrom.ProtokollFehler {
		JsonElement e = o.get(name);
		if (e == null || e.isJsonNull()) {
			throw new RegionStrom.ProtokollFehler("Feld '" + name + "' fehlt");
		}
		return e;
	}

	/** Die Region ist im Puffer groesser als {@code maxPufferBytes}. Eine Wiederholung hilft nicht. */
	static final class PufferUeberlauf extends IOException {
		private static final long serialVersionUID = 1L;

		PufferUeberlauf(String message) {
			super(message);
		}
	}

	/** Eine Region, die im Speicher liegt (oder deren Laden gescheitert ist); die Antwort des Dienstes ist geschlossen. */
	private final class Geholt {
		final RegionInfo region;
		final long since;
		/** Zaehler und Meldungen des Downloads (eigener Bericht: der Download laeuft in einem anderen Faden). */
		final AbgleichBericht bericht = new AbgleichBericht();
		private final ArrayDeque<QuellChunk> saetze = new ArrayDeque<>();
		private long puffer;
		RegionStrom.Ergebnis erg;
		IOException fehler;

		Geholt(RegionInfo region, long since) {
			this.region = region;
			this.since = since;
		}

		synchronized int anzahl() {
			return saetze.size();
		}

		synchronized boolean hinzu(QuellChunk c, long max) {
			int n = c.roh().daten().length;
			if (puffer + n > max) {
				return false;
			}
			saetze.add(c);
			puffer += n;
			pufferSpitze.accumulateAndGet(gepuffert.addAndGet(n), Math::max);
			return true;
		}

		/** Naechster Satz; seine Bytes zaehlen sofort nicht mehr (der Satz ist ab jetzt nur noch beim Aufrufer). */
		synchronized QuellChunk naechster() {
			QuellChunk c = saetze.pollFirst();
			if (c != null) {
				int n = c.roh().daten().length;
				puffer -= n;
				gepuffert.addAndGet(-n);
			}
			return c;
		}

		/** Verwirft den Puffer (Wiederholung, Fehler, Abbruch, Ende). Mehrfach aufrufbar. */
		synchronized void freigeben() {
			gepuffert.addAndGet(-puffer);
			puffer = 0;
			saetze.clear();
		}
	}

	/** Ein Download einer Region im Hilfsfaden. */
	private final class Laden {
		final RegionInfo region;
		final long since;
		Future<Geholt> future;
		volatile boolean abgebrochen;
		volatile Ueberwacht aktiv;

		Laden(RegionInfo region, long since) {
			this.region = region;
			this.since = since;
		}

		/** Wartet auf das Ergebnis; fragt dabei den Empfaenger (Abbruch, Levelwechsel). Null: Lauf soll enden, Download ist abgebrochen. */
		Geholt warten(ChunkEmpfaenger empfaenger) throws InterruptedException {
			for (;;) {
				try {
					return future.get(200, TimeUnit.MILLISECONDS);
				} catch (TimeoutException e) {
					if (!empfaenger.weiter()) {
						abbrechen();
						return null;
					}
				} catch (CancellationException e) {
					return null;
				} catch (ExecutionException e) {
					// laden() faengt alles; hier kaeme nur ein Programmfehler an
					throw new IllegalStateException("Download der Region " + region.x() + "," + region.z() + " abgestuerzt", e.getCause());
				}
			}
		}

		/** Bricht ab: Faden unterbrechen, Antwort schliessen, Puffer verwerfen. Mehrfach aufrufbar. */
		void abbrechen() {
			abgebrochen = true;
			future.cancel(true);
			Ueberwacht u = aktiv;
			if (u != null) {
				try {
					u.close();
				} catch (IOException ignore) {
					// egal
				}
			}
			if (future.state() == Future.State.SUCCESS) {
				future.resultNow().freigeben(); // fertig geladen, aber nie eingespeist
			}
		}
	}

	/** Laeuft im Hilfsfaden: laedt die Region ganz in den Speicher (mit Wiederholung) und meldet Fehler im Ergebnis. */
	private Geholt laden(Laden laden, ChunkEmpfaenger empfaenger) {
		RegionInfo r = laden.region;
		Geholt g = new Geholt(r, laden.since);
		try {
			versuchen("Region " + r.x() + "," + r.z(), g.bericht, () -> {
				ladeVersuch(g, laden, empfaenger);
				return null;
			});
		} catch (InterruptedException e) {
			laden.abgebrochen = true;
			Thread.currentThread().interrupt();
		} catch (IOException e) {
			g.fehler = e;
		} catch (OutOfMemoryError e) {
			g.freigeben();
			g.fehler = new PufferUeberlauf("Region " + r.x() + "," + r.z() + ": zu wenig Arbeitsspeicher");
		} catch (RuntimeException e) {
			g.fehler = new IOException("interner Fehler beim Laden: " + e.getClass().getSimpleName());
		}
		if (g.fehler != null || laden.abgebrochen) {
			g.freigeben();
		}
		return g;
	}

	/** Ein Versuch: Anfrage, Strom ganz lesen und pruefen, Satz fuer Satz in den Puffer; die Antwort ist danach zu. */
	private void ladeVersuch(Geholt g, Laden laden, ChunkEmpfaenger empfaenger) throws IOException, InterruptedException {
		RegionInfo r = g.region;
		if (laden.abgebrochen) {
			throw new InterruptedException();
		}
		g.freigeben(); // Puffer eines frueheren, gescheiterten Versuchs verwerfen: nichts wird doppelt geliefert
		g.bericht.chunksGesehen = 0;
		g.bericht.chunksAbgelehnt = 0;
		String pfad = "/v1/lod/region/" + r.x() + "/" + r.z() + "?since=" + g.since;
		long t0 = System.nanoTime();
		HttpResponse<InputStream> antwort = senden(pfad, g.bericht);
		PufferHandler h = new PufferHandler(g, empfaenger, laden);
		try (Ueberwacht us = new Ueberwacht(antwort.body())) {
			laden.aktiv = us;
			ScheduledFuture<?> f = waechter.scheduleWithFixedDelay(() -> us.pruefen(cfg.leerlauf().toNanos()), 200, 200, TimeUnit.MILLISECONDS);
			try {
				RegionStrom.Ergebnis e = RegionStrom.lesen(new BufferedInputStream(us, 64 * 1024), r.x(), r.z(), g.since,
					cfg.maxSatz(), cfg.maxRegionBytes(), h);
				if (laden.abgebrochen) {
					throw new InterruptedException();
				}
				if (h.ueberlauf) {
					throw new PufferUeberlauf("Region " + r.x() + "," + r.z() + ": mehr als " + cfg.maxPufferBytes()
						+ " Bytes Nutzdaten im Speicher (Grenze maxPufferBytes), Region wird nicht uebernommen");
				}
				g.erg = e;
			} catch (IOException e) {
				if (laden.abgebrochen) {
					throw new InterruptedException();
				}
				if (us.leerlaufAbbruch) {
					throw new WiederholbarFehler("Zeitueberschreitung: " + cfg.leerlauf().toSeconds() + " s keine Daten", 0);
				}
				throw e;
			} finally {
				f.cancel(false);
				laden.aktiv = null;
				g.bericht.bytes += us.bytes;
				g.bericht.netzNs += us.netzNs;
			}
		} finally {
			// Antwort geschlossen (try-with-resources): so lange war der Platz im Dienst belegt
			long d = System.nanoTime() - t0;
			g.bericht.platzNsMax = Math.max(g.bericht.platzNsMax, d);
			g.bericht.platzNsSumme += d;
		}
	}

	/** Verbindet den Parser (Faden des Downloads) mit dem Puffer; die Vorrangregel spart schon hier Bytes. */
	private final class PufferHandler implements RegionStrom.Handler {
		private final Geholt g;
		private final ChunkEmpfaenger empfaenger;
		private final Laden laden;
		boolean ueberlauf;

		PufferHandler(Geholt g, ChunkEmpfaenger empfaenger, Laden laden) {
			this.g = g;
			this.empfaenger = empfaenger;
			this.laden = laden;
		}

		@Override
		public boolean weiter() {
			return !laden.abgebrochen;
		}

		@Override
		public boolean wollen(int chunkX, int chunkZ, long zeit) {
			g.bericht.chunksGesehen++;
			boolean ja = empfaenger.interessiert(chunkX, chunkZ, zeit);
			if (!ja) {
				g.bericht.chunksAbgelehnt++;
			}
			return ja;
		}

		@Override
		public boolean satz(QuellChunk chunk) {
			if (!g.hinzu(chunk, cfg.maxPufferBytes())) {
				ueberlauf = true;
				return false;
			}
			return true;
		}
	}

	// ---------------------------------------------------------------------------------------------

	/** Sendet eine GET-Anfrage und prueft den Statuscode. Das Token steht nur im Header, nie in Meldungen. */
	private HttpResponse<InputStream> senden(String pfad, AbgleichBericht b) throws IOException, InterruptedException {
		HttpRequest.Builder rb = HttpRequest.newBuilder(URI.create(basis + pfad))
			.GET()
			.timeout(cfg.antwortKopf())
			.header("Accept", "application/octet-stream, application/json")
			.header("User-Agent", "wanderwelt-lodsync");
		if (!token.isEmpty()) {
			rb.header("Authorization", "Bearer " + token);
		}
		zusatzKopf.forEach(rb::header);
		b.anfragen++;
		HttpResponse<InputStream> r;
		try {
			r = client.send(rb.build(), HttpResponse.BodyHandlers.ofInputStream());
		} catch (HttpTimeoutException e) {
			throw new WiederholbarFehler("Zeitueberschreitung beim Warten auf die Antwort", 0);
		} catch (IOException e) {
			throw new WiederholbarFehler("Netzfehler (" + e.getClass().getSimpleName() + ")", 0);
		}
		int sc = r.statusCode();
		if (sc == 200 || sc == 204) {
			return r;
		}
		long retryAfter = retryAfterMs(r);
		try (InputStream in = r.body()) {
			// Rest verwerfen, damit die Verbindung sauber freigegeben wird (begrenzt)
			in.readNBytes(4096);
		} catch (IOException ignore) {
			// egal
		}
		if (sc == 401 || sc == 403) {
			throw new AuthFehler(authText + " (HTTP " + sc + "): " + authHinweis);
		}
		if (sc == 429 || (sc >= 500 && sc <= 599)) {
			throw new WiederholbarFehler("Dienst meldet HTTP " + sc, retryAfter, sc == 429);
		}
		if (sc >= 300 && sc <= 399) {
			throw new RegionStrom.ProtokollFehler("Umleitung (HTTP " + sc + ") wird nicht verfolgt: url in wanderwelt-lodsync.json anpassen");
		}
		throw new RegionStrom.ProtokollFehler("unerwartete Antwort HTTP " + sc + " auf " + pfadOhneQuery(pfad));
	}

	private static String pfadOhneQuery(String pfad) {
		int q = pfad.indexOf('?');
		return q < 0 ? pfad : pfad.substring(0, q);
	}

	private static long retryAfterMs(HttpResponse<?> r) {
		String v = r.headers().firstValue("Retry-After").orElse(null);
		if (v == null) {
			return 0;
		}
		try {
			long s = Long.parseLong(v.trim());
			return s < 0 ? 0 : Math.min(s, 86_400L) * 1000L;
		} catch (NumberFormatException e) {
			return 0; // HTTP-Datum wird nicht ausgewertet, es gilt der normale Backoff
		}
	}

	/** Fuehrt {@code v} mit Wiederholung bei voruebergehenden Fehlern aus (Backoff, {@code Retry-After}). */
	private <T> T versuchen(String was, AbgleichBericht b, Versuch<T> v) throws IOException, InterruptedException {
		int n = 1; // Versuche mit Netz-/Dienstfehler
		int voll = 0; // Wiederholungen nach 429
		for (;;) {
			try {
				return v.lauf();
			} catch (AuthFehler | RegionStrom.ProtokollFehler | PufferUeberlauf e) {
				throw e;
			} catch (IOException e) {
				long retryAfter = e instanceof WiederholbarFehler w ? w.retryAfterMs : 0;
				long backoff;
				if (e instanceof WiederholbarFehler w && w.dienstVoll) {
					// Dienst voll (429): nach Retry-After erneut fragen, gleichmaessig (ohne Verdoppeln), mit etwas
					// Streuung, damit wartende Clients nicht im Gleichschritt kommen; eigenes Budget
					if (++voll > cfg.max429Versuche()) {
						throw new IOException(was + ": " + e.getMessage() + " (nach " + voll + " Wartezeiten aufgegeben)");
					}
					backoff = cfg.backoffMs() + java.util.concurrent.ThreadLocalRandom.current().nextLong(cfg.backoffMs() + 1);
				} else {
					if (n >= cfg.maxVersuche()) {
						throw new IOException(was + ": " + e.getMessage() + " (nach " + n + " Versuchen aufgegeben)");
					}
					backoff = cfg.backoffMs() << Math.min(n - 1, 20);
					n++;
				}
				long warte = Math.min(Math.max(backoff, retryAfter), cfg.maxWarteMs());
				b.wiederholungen++;
				int nr = e instanceof WiederholbarFehler w && w.dienstVoll ? voll : n - 1;
				b.meldungen.add(was + ": " + e.getMessage() + ", Wiederholung " + nr + " in " + warte + " ms");
				if (warte > 0) {
					Thread.sleep(warte);
				}
			}
		}
	}

	/** Zaehlt Bytes und Lesezeit, merkt, wann ein Lesezugriff haengt, und erlaubt das Schliessen von aussen. */
	static final class Ueberwacht extends FilterInputStream {
		long bytes;
		long netzNs;
		private volatile long leseStart;
		private volatile boolean liest;
		volatile boolean leerlaufAbbruch;

		Ueberwacht(InputStream in) {
			super(in);
		}

		void pruefen(long leerlaufNs) {
			if (liest && System.nanoTime() - leseStart > leerlaufNs) {
				leerlaufAbbruch = true;
				try {
					in.close();
				} catch (IOException ignore) {
					// egal
				}
			}
		}

		@Override
		public int read() throws IOException {
			byte[] one = new byte[1];
			int n = read(one, 0, 1);
			return n < 0 ? -1 : one[0] & 0xFF;
		}

		@Override
		public int read(byte[] b, int off, int len) throws IOException {
			leseStart = System.nanoTime();
			liest = true;
			try {
				int n = in.read(b, off, len);
				if (n > 0) {
					bytes += n;
				}
				return n;
			} finally {
				liest = false;
				netzNs += System.nanoTime() - leseStart;
			}
		}

		@Override
		public long skip(long n) throws IOException {
			if (n <= 0) {
				return 0;
			}
			byte[] tmp = new byte[(int) Math.min(8192, Math.max(1, n))];
			int r = read(tmp, 0, (int) Math.min(tmp.length, n));
			return Math.max(r, 0);
		}
	}
}
