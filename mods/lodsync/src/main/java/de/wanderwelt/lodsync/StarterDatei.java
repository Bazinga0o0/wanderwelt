package de.wanderwelt.lodsync;

import com.google.gson.JsonArray;
import com.google.gson.JsonElement;
import com.google.gson.JsonObject;
import com.google.gson.JsonParseException;
import com.google.gson.JsonParser;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.NoSuchFileException;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.function.Function;
import java.util.function.LongPredicate;

/**
 * Die Datei {@code lodsync-starter.json}, in der der Wanderwelt-Starter Port und Geheimnis seines lokalen Weiterleiters
 * nennt ({@code %LOCALAPPDATA%\wanderwelt\lodsync-starter.json}):
 * {@code {"version":1,"port":N,"token":"...","pid":N,"gruppen":[{"adresse":"mc.example:15565","name":"..."}]}}.
 * Beim sauberen Beenden loescht der Starter sie (oder setzt {@code "laeuft":false}). Das Geheimnis steht in
 * keiner Meldung dieser Klasse.
 */
final class StarterDatei {
	static final String DATEI_NAME = "lodsync-starter.json";
	static final int VERSION = 1;
	/** Groesser ist die Datei nie (Port, Geheimnis, ein paar Gruppen). */
	private static final long MAX_BYTES = 256 * 1024;

	private StarterDatei() {
	}

	/** Gueltiger Inhalt. {@code token} ist geheim: nie ausgeben. */
	record Inhalt(int port, String token, List<String> adressen) {
		@Override
		public String toString() {
			return "Inhalt[port=" + port + ", gruppen=" + adressen.size() + "]";
		}
	}

	/** Entweder {@code inhalt} oder {@code problem} (Text fuer das Log, ohne Geheimnis). */
	record Ergebnis(Inhalt inhalt, String problem) {
		static Ergebnis ok(Inhalt i) {
			return new Ergebnis(i, null);
		}

		static Ergebnis problem(String text) {
			return new Ergebnis(null, text);
		}
	}

	/**
	 * Ort der Datei: {@code WANDERWELT_HOME} (wie der Starter), sonst {@code %LOCALAPPDATA%\wanderwelt}, sonst
	 * {@code <user.home>\AppData\Local\wanderwelt}.
	 *
	 * @param env Umgebungsvariablen (Tests geben eigene Werte)
	 */
	static Path standardPfad(Function<String, String> env, String userHome) {
		String home = leerZuNull(env.apply("WANDERWELT_HOME"));
		if (home != null) {
			return Path.of(home).resolve(DATEI_NAME);
		}
		String local = leerZuNull(env.apply("LOCALAPPDATA"));
		if (local != null) {
			return Path.of(local, "wanderwelt", DATEI_NAME);
		}
		return Path.of(userHome == null ? "." : userHome, "AppData", "Local", "wanderwelt", DATEI_NAME);
	}

	private static String leerZuNull(String s) {
		return s == null || s.isBlank() ? null : s.trim();
	}

	/**
	 * Liest und prueft die Datei: vorhanden, lesbar, Version 1, {@code laeuft} nicht {@code false}, Port 1 bis 65535,
	 * Geheimnis vorhanden, Prozess {@code pid} lebt noch (sonst ist es ein Rest eines abgestuerzten Starters).
	 * Wird die Datei gerade ersetzt (unter Windows kurz gesperrt), wird bis zu dreimal kurz erneut gelesen.
	 */
	static Ergebnis lesen(Path datei, LongPredicate pidLebt) {
		String text = null;
		IOException letzter = null;
		for (int versuch = 0; versuch < 3 && text == null; versuch++) {
			try {
				if (Files.size(datei) > MAX_BYTES) {
					return Ergebnis.problem("Starter-Datei " + datei + " ist unplausibel gross");
				}
				text = Files.readString(datei, StandardCharsets.UTF_8);
			} catch (NoSuchFileException e) {
				return Ergebnis.problem("Der Wanderwelt-Starter laeuft nicht (keine Datei " + datei + ")");
			} catch (IOException e) {
				letzter = e;
				try {
					Thread.sleep(50);
				} catch (InterruptedException ie) {
					Thread.currentThread().interrupt();
					break;
				}
			}
		}
		if (text == null) {
			return Ergebnis.problem("Starter-Datei " + datei + " nicht lesbar" + (letzter == null ? "" : " (" + letzter.getClass().getSimpleName() + ")"));
		}
		JsonObject o;
		try {
			JsonElement e = JsonParser.parseString(text);
			if (!e.isJsonObject()) {
				return Ergebnis.problem("Starter-Datei ist kein JSON-Objekt");
			}
			o = e.getAsJsonObject();
		} catch (JsonParseException e) {
			return Ergebnis.problem("Starter-Datei ist kein gueltiges JSON");
		}
		try {
			if (zahl(o, "version", -1) != VERSION) {
				return Ergebnis.problem("Starter-Datei hat eine unbekannte Version (erwartet " + VERSION + "): Mod und Starter passen nicht zusammen");
			}
			if (o.has("laeuft") && !(o.get("laeuft").isJsonPrimitive() && o.get("laeuft").getAsBoolean())) {
				return Ergebnis.problem("Der Wanderwelt-Starter wurde beendet (laeuft=false)");
			}
			long pid = zahl(o, "pid", 0);
			if (pid > 0 && !pidLebt.test(pid)) {
				return Ergebnis.problem("Der Wanderwelt-Starter (pid " + pid + ") laeuft nicht mehr (Datei ist ein Rest)");
			}
			long port = zahl(o, "port", 0);
			if (port < 1 || port > 65535) {
				return Ergebnis.problem("Starter-Datei: ungueltiger Port");
			}
			String token = o.has("token") && o.get("token").isJsonPrimitive() ? o.get("token").getAsString().trim() : "";
			if (token.isEmpty()) {
				return Ergebnis.problem("Starter-Datei: kein Geheimnis (token)");
			}
			List<String> adressen = new ArrayList<>();
			if (o.has("gruppen") && o.get("gruppen").isJsonArray()) {
				JsonArray a = o.getAsJsonArray("gruppen");
				for (JsonElement g : a) {
					if (g.isJsonObject() && g.getAsJsonObject().has("adresse") && g.getAsJsonObject().get("adresse").isJsonPrimitive()) {
						String ad = g.getAsJsonObject().get("adresse").getAsString().trim();
						if (!ad.isEmpty()) {
							adressen.add(ad);
						}
					}
				}
			}
			return Ergebnis.ok(new Inhalt((int) port, token, List.copyOf(adressen)));
		} catch (RuntimeException e) { // z. B. falscher Typ eines Feldes
			return Ergebnis.problem("Starter-Datei hat ein unerwartetes Format");
		}
	}

	private static long zahl(JsonObject o, String name, long standard) {
		if (!o.has(name) || !o.get(name).isJsonPrimitive()) {
			return standard;
		}
		return o.get(name).getAsLong();
	}

	/** Lebt der Prozess mit dieser Kennung noch? (Standard fuer {@link #lesen}.) */
	static boolean prozessLebt(long pid) {
		return ProcessHandle.of(pid).map(ProcessHandle::isAlive).orElse(false);
	}
}
