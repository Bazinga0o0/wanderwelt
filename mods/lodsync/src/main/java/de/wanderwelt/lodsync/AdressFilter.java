package de.wanderwelt.lodsync;

import java.util.List;
import java.util.Locale;

/**
 * Reiner Adressabgleich fuer {@code adressen} in der Konfiguration. Ein Eintrag ist ein Hostname oder
 * {@code host:port} (auch IPv4, IPv6 als {@code [::1]} oder {@code [::1]:25565}). Gross-/Kleinschreibung
 * und ein Punkt am Ende des Hostnamens zaehlen nicht. Ohne Port im Eintrag passt jeder Port; mit Port
 * muss der Port der Verbindung gleich sein (fehlt er dort, gilt 25565). Eine leere Liste passt auf jede Adresse;
 * ein nicht lesbarer Eintrag passt auf keine.
 */
final class AdressFilter {
	static final int STANDARD_PORT = 25565;

	private AdressFilter() {
	}

	/** Host (klein) und Port (-1 = keiner). */
	record Adresse(String host, int port) {
	}

	/** Liest {@code host}, {@code host:port}, {@code [v6]}, {@code [v6]:port}; sonst {@code null}. */
	static Adresse lesen(String roh) {
		if (roh == null) {
			return null;
		}
		String s = roh.trim().toLowerCase(Locale.ROOT);
		if (s.isEmpty()) {
			return null;
		}
		String host;
		String port = null;
		if (s.startsWith("[")) {
			int ende = s.indexOf(']');
			if (ende < 2) {
				return null;
			}
			host = s.substring(1, ende);
			String rest = s.substring(ende + 1);
			if (!rest.isEmpty()) {
				if (!rest.startsWith(":")) {
					return null;
				}
				port = rest.substring(1);
			}
		} else {
			int erster = s.indexOf(':');
			if (erster < 0) {
				host = s;
			} else if (erster == s.lastIndexOf(':')) {
				host = s.substring(0, erster);
				port = s.substring(erster + 1);
			} else {
				host = s; // mehrere ':' ohne Klammern: blanke IPv6-Adresse ohne Port
			}
		}
		while (host.endsWith(".")) {
			host = host.substring(0, host.length() - 1);
		}
		if (host.isEmpty() || host.chars().anyMatch(c -> c <= ' ' || c == '/' || c == '\\' || c == '@')) {
			return null;
		}
		int p = -1;
		if (port != null) {
			if (port.isEmpty() || port.length() > 5 || !port.chars().allMatch(c -> c >= '0' && c <= '9')) {
				return null;
			}
			p = Integer.parseInt(port);
			if (p < 1 || p > 65535) {
				return null;
			}
		}
		return new Adresse(host, p);
	}

	/** Gilt der Hook fuer diese Verbindung? {@code liste} leer oder {@code null}: ja. */
	static boolean passt(List<String> liste, String serverAdresse) {
		if (liste == null || liste.isEmpty()) {
			return true;
		}
		Adresse server = lesen(serverAdresse);
		if (server == null) {
			return false;
		}
		int serverPort = server.port() < 0 ? STANDARD_PORT : server.port();
		for (String eintrag : liste) {
			Adresse e = lesen(eintrag);
			if (e == null || !e.host().equals(server.host())) {
				continue;
			}
			if (e.port() < 0 || e.port() == serverPort) {
				return true;
			}
		}
		return false;
	}
}
