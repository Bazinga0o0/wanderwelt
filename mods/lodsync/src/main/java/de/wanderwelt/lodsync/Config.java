package de.wanderwelt.lodsync;

import com.google.gson.GsonBuilder;
import com.google.gson.JsonElement;
import com.google.gson.JsonParseException;
import com.google.gson.JsonParser;
import com.google.gson.annotations.SerializedName;

import java.io.IOException;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Locale;

/**
 * Einstellungen aus {@code config/wanderwelt-lodsync.json}. Ohne passende Quelle tut die Mod nichts.
 * Werte ausserhalb der Grenzen werden begrenzt. Das Token wird nie ausgegeben ({@link #toString()}
 * und {@link #beschreibung()} nennen es nicht).
 */
public final class Config {
	public static final String TYP_ORDNER = "ordner";
	public static final String TYP_HTTP = "http";
	/** Koordinator ueber den lokalen Weiterleiter des Wanderwelt-Starters (siehe {@link StarterQuelle}). */
	public static final String TYP_STARTER = "starter";

	/**
	 * {@code ordner}, {@code http} oder {@code starter}. Leer: {@code http}, wenn nur {@code url} gesetzt ist,
	 * {@code ordner}, wenn {@code quelle} gesetzt ist, sonst {@code starter} (Normalfall fuer Spieler: ohne
	 * Konfigurationsdatei liest die Mod {@code lodsync-starter.json} des Wanderwelt-Starters).
	 */
	@SerializedName("quelle_typ")
	public String quelleTyp = "";

	/** Ordner mit Region-Dateien (r.X.Z.mca) oder ein Weltordner (dann wird region/ gesucht). */
	@SerializedName("quelle")
	public String quelle = "";

	/** Basis-URL des Koordinators (nur {@code quelle_typ=http}), z. B. {@code https://koordinator.example:8443}. */
	@SerializedName("url")
	public String url = "";

	/** Bearer-Token fuer den Koordinator (nur {@code quelle_typ=http}). Wird nie geloggt. */
	@SerializedName("token")
	public String token = "";

	/**
	 * Ort von {@code lodsync-starter.json} (nur {@code quelle_typ=starter}; Standard: {@code %LOCALAPPDATA%\wanderwelt},
	 * siehe {@link StarterDatei#standardPfad}). {@code url} und {@code token} gelten dann nicht.
	 */
	@SerializedName("starter_datei")
	public String starterDatei = "";

	/** Mindestabstand zwischen zwei Einspeisungen in Millisekunden (1 ... 1000). */
	@SerializedName("drosselung_ms")
	public int drosselungMs = 12;

	/** Hoechstzahl Chunks je Lauf (1 ... 1_000_000). */
	@SerializedName("max_chunks")
	public int maxChunks = 2000;

	/** Abstand zwischen zwei Abgleichen in Sekunden (10 ... 86400); 0 = nur beim Beitritt und beim Bereichswechsel. */
	@SerializedName("intervall_s")
	public int intervallS = 300;

	/**
	 * Eigener DH-Ordner je Welt (siehe {@link WeltOrdner}): {@code Distant_Horizons_server_data/<Server>@<Seed-Hash>/<Dimension>}.
	 * Unabhaengig von der Quelle: wirkt auch ohne {@code quelle}/{@code url}. Standard {@code true}: wirkt dann aber nur mit
	 * einer Welt-ID vom Wanderwelt-Server (ohne ID bleibt DHs Standardordner, kein Seed-Hash-Override); die Mod aendert
	 * so nichts an fremden Servern. Steht {@code ordner_je_welt: true} ausdruecklich in der Datei, gilt wie bisher auch der
	 * Seed-Hash als Rueckfall ({@link #seedRueckfall}).
	 */
	@SerializedName("ordner_je_welt")
	public boolean ordnerJeWelt = true;

	/**
	 * Wahr, wenn {@code ordner_je_welt: true} ausdruecklich in der Datei steht (bestehende Konfigurationen): dann wird ohne
	 * Welt-ID der Seed-Hash als Ordnerkennung genommen. Nicht aus der Datei lesbar, nur von {@link #laden} gesetzt.
	 */
	public transient boolean seedRueckfall = false;

	/**
	 * Hostnamen oder {@code host:port}, fuer die der Ordner je Welt gilt. Leer = alle Mehrspieler-Server.
	 * Ein Eintrag, der sich nicht lesen laesst, trifft nie zu (die Liste wird dadurch nicht stillschweigend zu "alle").
	 */
	@SerializedName("adressen")
	public java.util.List<String> adressen = new java.util.ArrayList<>();

	public static Config laden(Path datei) {
		Config c = new Config();
		if (Files.isRegularFile(datei)) {
			try {
				JsonElement wurzel = JsonParser.parseString(Files.readString(datei, StandardCharsets.UTF_8));
				Config gelesen = new GsonBuilder().create().fromJson(wurzel, Config.class);
				if (gelesen != null) {
					c = gelesen;
					c.seedRueckfall = c.ordnerJeWelt && wurzel.isJsonObject()
						&& wurzel.getAsJsonObject().has("ordner_je_welt") && !wurzel.getAsJsonObject().get("ordner_je_welt").isJsonNull();
				}
			} catch (IOException | JsonParseException e) {
				LodSyncClient.LOGGER.warn("[lodsync] {} nicht lesbar, Standardwerte: {}", datei, e.toString());
				c = new Config();
			}
		}
		c.begrenzen();
		return c;
	}

	void begrenzen() {
		if (quelle == null) {
			quelle = "";
		}
		if (url == null) {
			url = "";
		}
		if (token == null) {
			token = "";
		}
		if (quelleTyp == null) {
			quelleTyp = "";
		}
		if (starterDatei == null) {
			starterDatei = "";
		}
		starterDatei = starterDatei.trim();
		java.util.List<String> bereinigt = new java.util.ArrayList<>();
		if (adressen != null) {
			for (String a : adressen) {
				bereinigt.add(a == null ? "" : a.trim());
			}
		}
		adressen = bereinigt;
		quelleTyp = quelleTyp.trim().toLowerCase(Locale.ROOT);
		if (quelleTyp.isEmpty()) {
			if (quelle.isBlank()) {
				quelleTyp = url.isBlank() ? TYP_STARTER : TYP_HTTP;
			} else {
				quelleTyp = TYP_ORDNER;
			}
		}
		url = url.trim();
		token = token.trim();
		drosselungMs = Math.max(1, Math.min(1000, drosselungMs));
		maxChunks = Math.max(1, Math.min(1_000_000, maxChunks));
		if (intervallS != 0) {
			intervallS = Math.max(10, Math.min(86_400, intervallS));
		}
	}

	public boolean istHttp() {
		return TYP_HTTP.equals(quelleTyp);
	}

	public boolean istStarter() {
		return TYP_STARTER.equals(quelleTyp);
	}

	/** Ort von {@code lodsync-starter.json}: {@code starter_datei}, sonst der Standardort des Starters. */
	public Path starterDateiPfad() {
		if (!starterDatei.isEmpty()) {
			return Path.of(starterDatei);
		}
		return StarterDatei.standardPfad(System::getenv, System.getProperty("user.home"));
	}

	/** Gueltige Basis-URL (http oder https, mit Host) oder null. */
	public URI basisUri() {
		if (url.isBlank()) {
			return null;
		}
		try {
			URI u = URI.create(url);
			String s = u.getScheme();
			if (s == null || !(s.equalsIgnoreCase("http") || s.equalsIgnoreCase("https")) || u.getHost() == null) {
				return null;
			}
			return u;
		} catch (IllegalArgumentException e) {
			return null;
		}
	}

	/** Ist die Konfiguration fuer den gewaehlten Typ vollstaendig und plausibel? */
	public boolean aktiv() {
		if (istHttp()) {
			return basisUri() != null;
		}
		if (istStarter()) {
			return true; // Datei und Weiterleiter werden bei jedem Abgleich geprueft (StarterQuelle)
		}
		return TYP_ORDNER.equals(quelleTyp) && !quelle.isBlank();
	}

	/** Hinweis, warum {@link #aktiv()} falsch ist (fuer das Log), sonst null. */
	public String problem() {
		if (aktiv()) {
			return null;
		}
		if (istHttp()) {
			return "quelle_typ=http, aber url fehlt oder ist keine http(s)-Adresse";
		}
		if (!TYP_ORDNER.equals(quelleTyp)) {
			return "unbekannter quelle_typ '" + quelleTyp + "' (ordner, http oder starter)";
		}
		return "keine Quelle in wanderwelt-lodsync.json";
	}

	/** Kurzbeschreibung fuer das Log, ohne Token. */
	public String beschreibung() {
		if (istHttp()) {
			URI u = basisUri();
			String basis = u == null ? "?" : u.getScheme() + "://" + u.getHost() + (u.getPort() >= 0 ? ":" + u.getPort() : "");
			return "http " + basis + " (Token " + (token.isEmpty() ? "fehlt" : "gesetzt") + ")";
		}
		if (istStarter()) {
			return "starter " + (starterDatei.isEmpty() ? StarterDatei.DATEI_NAME : starterDatei);
		}
		return "ordner " + quelle;
	}

	@Override
	public String toString() {
		return "Config[" + beschreibung() + ", drosselung_ms=" + drosselungMs + ", max_chunks=" + maxChunks
			+ ", intervall_s=" + intervallS + "]";
	}
}
