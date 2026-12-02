package de.wanderwelt.lodsync;

import java.net.InetSocketAddress;
import java.net.Socket;
import java.net.URI;
import java.nio.file.Path;
import java.util.HashSet;
import java.util.Map;
import java.util.Set;
import java.util.function.IntPredicate;
import java.util.function.LongPredicate;
import java.util.function.Supplier;

/**
 * Quelle {@code quelle_typ=starter}: der HTTP-Dienst des Koordinators ueber den lokalen Weiterleiter des
 * Wanderwelt-Starters. Der Koordinator kennt kein Bearer-Token der Mod (er prueft die Anmeldung des Spielers
 * ueber tunneld); der Starter hat diese Anmeldung und reicht nur die LOD-Abfragen weiter. Port und Geheimnis
 * stehen in {@code lodsync-starter.json} (siehe {@link StarterDatei}); die Mod liest die Datei vor jedem Abgleich
 * (der Starter kann zwischendurch neu gestartet worden sein) und sendet
 * {@code X-Wanderwelt-Token} und {@code X-Wanderwelt-Server} (die Adresse des Servers, mit dem der Spieler verbunden ist;
 * daran erkennt der Starter die Gruppe und ihre Welt).
 *
 * <p>Ist die Datei weg, {@code laeuft:false}, der Prozess tot, der Port nicht erreichbar, der Server keiner
 * Gruppe des Starters zugeordnet oder keine Serververbindung da, tut die Quelle nichts: der Abgleich endet sofort
 * mit einer Meldung. Dieselbe Ursache steht nur <b>einmal</b> im Log (Warnung). Es gibt keine Wiederholungsschleife;
 * der naechste Abgleich (Autostart, Intervall, Bereichswechsel) prueft neu und nimmt die Arbeit auf, sobald der
 * Starter da ist. Das Geheimnis steht nie in einer Meldung.
 */
public final class StarterQuelle implements ChunkQuelle {
	static final String KOPF_TOKEN = "X-Wanderwelt-Token";
	static final String KOPF_SERVER = "X-Wanderwelt-Server";

	private final Path datei;
	private final Supplier<String> serverAdresse;
	private final int dataVersion;
	private final HttpEinstellungen cfg;
	private final LongPredicate pidLebt;
	private final IntPredicate portErreichbar;

	private HttpQuelle innen;
	private String innenSchluessel;
	private final Set<String> gemeldet = new HashSet<>();
	private int logZaehler;

	/**
	 * @param datei Ort von {@code lodsync-starter.json}
	 * @param serverAdresse liefert die Adresse des verbundenen Servers (oder {@code null}: keine Verbindung)
	 */
	public StarterQuelle(Path datei, Supplier<String> serverAdresse, int dataVersion, HttpEinstellungen cfg) {
		this(datei, serverAdresse, dataVersion, cfg, StarterDatei::prozessLebt, StarterQuelle::erreichbar);
	}

	StarterQuelle(Path datei, Supplier<String> serverAdresse, int dataVersion, HttpEinstellungen cfg, LongPredicate pidLebt,
		IntPredicate portErreichbar) {
		this.datei = datei;
		this.serverAdresse = serverAdresse;
		this.dataVersion = dataVersion;
		this.cfg = cfg;
		this.pidLebt = pidLebt;
		this.portErreichbar = portErreichbar;
	}

	static boolean erreichbar(int port) {
		try (Socket s = new Socket()) {
			s.connect(new InetSocketAddress("127.0.0.1", port), 1000);
			return true;
		} catch (java.io.IOException e) {
			return false;
		}
	}

	@Override
	public String beschreibung() {
		return "starter " + datei.getFileName();
	}

	@Override
	public synchronized void zuruecksetzen() {
		if (innen != null) {
			innen.zuruecksetzen();
		}
	}

	/** Zahl der Warnungen, die diese Quelle ins Log geschrieben hat (Tests). */
	synchronized int logMeldungen() {
		return logZaehler;
	}

	/** Beendet Hintergrundfaeden der inneren Quelle (Tests, sauberes Herunterfahren). */
	public synchronized void schliessen() {
		if (innen != null) {
			innen.schliessen();
			innen = null;
			innenSchluessel = null;
		}
	}

	@Override
	public AbgleichBericht abgleichen(int[] mitte, ChunkEmpfaenger empfaenger) throws InterruptedException {
		AbgleichBericht b = new AbgleichBericht();
		HttpQuelle quelle;
		synchronized (this) {
			StarterDatei.Ergebnis e = StarterDatei.lesen(datei, pidLebt);
			if (e.problem() != null) {
				return nichtsTun(b, e.problem());
			}
			StarterDatei.Inhalt inhalt = e.inhalt();
			String server = serverAdresse.get();
			if (server == null || server.isBlank()) {
				return nichtsTun(b, "keine Serververbindung (Einzelspieler oder Replay): nichts zu holen");
			}
			if (!inhalt.adressen().isEmpty() && !AdressFilter.passt(inhalt.adressen(), server)) {
				return nichtsTun(b, "Der Server " + server + " gehoert zu keiner Wanderwelt-Gruppe des Starters");
			}
			if (!portErreichbar.test(inhalt.port())) {
				return nichtsTun(b, "Der Weiterleiter des Wanderwelt-Starters (Port " + inhalt.port() + ") ist nicht erreichbar");
			}
			// Die Quelle bleibt, solange Port, Geheimnis und Server gleich sind (der Merkstand bleibt); sonst neu.
			String schluessel = inhalt.port() + "|" + inhalt.token() + "|" + server;
			if (innen == null || !schluessel.equals(innenSchluessel)) {
				if (innen != null) {
					innen.schliessen();
				}
				innen = new HttpQuelle(URI.create("http://127.0.0.1:" + inhalt.port()), "", dataVersion, cfg,
					Map.of(KOPF_TOKEN, inhalt.token(), KOPF_SERVER, server),
					"Der Starter-Weiterleiter lehnt ab",
					"Starter neu starten oder Spiel neu starten (das Geheimnis wechselt bei jedem Start des Starters)");
				innenSchluessel = schluessel;
			}
			quelle = innen;
			gemeldet.clear(); // laeuft wieder: eine spaetere Stoerung wird erneut gemeldet
		}
		return quelle.abgleichen(mitte, empfaenger);
	}

	/** Meldet die Ursache einmal im Log; der Abgleich endet ohne Wiederholung. */
	private AbgleichBericht nichtsTun(AbgleichBericht b, String problem) {
		if (gemeldet.add(problem)) {
			logZaehler++;
			LodSyncClient.LOGGER.warn("[lodsync] Quelle starter: {} - die Mod tut nichts, bis das behoben ist", problem);
		}
		b.abbruch = problem;
		return b;
	}
}
