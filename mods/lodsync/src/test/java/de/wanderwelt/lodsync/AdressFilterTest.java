package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.List;
import org.junit.jupiter.api.Test;

class AdressFilterTest {
	@Test
	void leereListeGiltFuerAlle() {
		assertTrue(AdressFilter.passt(List.of(), "irgendwas.example"));
		assertTrue(AdressFilter.passt(null, "irgendwas.example"));
		assertTrue(AdressFilter.passt(List.of(), ""), "auch ohne lesbare Adresse (Filter aus)");
	}

	@Test
	void hostnameOhnePortPasstAufJedenPort() {
		List<String> l = List.of("mc.example.org");
		assertTrue(AdressFilter.passt(l, "mc.example.org"));
		assertTrue(AdressFilter.passt(l, "mc.example.org:25565"));
		assertTrue(AdressFilter.passt(l, "mc.example.org:30000"));
		assertFalse(AdressFilter.passt(l, "other.example.org"));
		assertFalse(AdressFilter.passt(l, "xmc.example.org"));
		assertFalse(AdressFilter.passt(l, "mc.example.org.evil.com"));
	}

	@Test
	void eintragMitPortPasstNurAufDiesenPort() {
		List<String> l = List.of("mc.example.org:30000");
		assertTrue(AdressFilter.passt(l, "mc.example.org:30000"));
		assertFalse(AdressFilter.passt(l, "mc.example.org"));
		assertFalse(AdressFilter.passt(l, "mc.example.org:25565"));
	}

	@Test
	void fehlenderPortDerVerbindungIstStandardPort() {
		assertTrue(AdressFilter.passt(List.of("mc.example.org:25565"), "mc.example.org"));
		assertTrue(AdressFilter.passt(List.of("mc.example.org"), "mc.example.org:25565"));
	}

	@Test
	void grossKleinUndPunktAmEndeEgal() {
		assertTrue(AdressFilter.passt(List.of("MC.Example.ORG"), "mc.example.org"));
		assertTrue(AdressFilter.passt(List.of("mc.example.org"), "MC.EXAMPLE.ORG:25565"));
		assertTrue(AdressFilter.passt(List.of("mc.example.org."), "mc.example.org"));
		assertTrue(AdressFilter.passt(List.of("  mc.example.org  "), "mc.example.org"));
	}

	@Test
	void mehrereEintraegeEinerGenuegt() {
		List<String> l = List.of("a.example", "b.example:1234", "127.0.0.1");
		assertTrue(AdressFilter.passt(l, "b.example:1234"));
		assertTrue(AdressFilter.passt(l, "127.0.0.1:25599"));
		assertFalse(AdressFilter.passt(l, "b.example"));
		assertFalse(AdressFilter.passt(l, "localhost"));
	}

	@Test
	void ipv6() {
		assertEquals(new AdressFilter.Adresse("::1", 25565), AdressFilter.lesen("[::1]:25565"));
		assertEquals(new AdressFilter.Adresse("::1", -1), AdressFilter.lesen("[::1]"));
		assertEquals(new AdressFilter.Adresse("::1", -1), AdressFilter.lesen("::1"));
		assertTrue(AdressFilter.passt(List.of("[::1]"), "[::1]:30000"));
		assertFalse(AdressFilter.passt(List.of("[::1]:1"), "[::1]:2"));
		assertNull(AdressFilter.lesen("[::1"));
		assertNull(AdressFilter.lesen("[::1]x"));
		assertNull(AdressFilter.lesen("[]"));
	}

	@Test
	void nichtLesbareEintraegeTreffenNie() {
		for (String schlecht : new String[] {"", "   ", ":25565", "host:", "host:abc", "host:0", "host:65536", "host:-1", "host:123456",
			"ho st", "http://host", "host/pfad", "user@host", "host:1:2"}) {
			// "host:1:2" ist als blanke IPv6-Adresse lesbar, trifft aber den Host "host" nie
			assertFalse(AdressFilter.passt(List.of(schlecht), "host"), "Eintrag '" + schlecht + "' darf nicht auf 'host' passen");
		}
		for (String schlecht : new String[] {"", "   ", ":25565", "host:", "host:abc", "host:0", "host:65536", "host:-1", "host:123456",
			"ho st", "http://host", "host/pfad", "user@host"}) {
			assertNull(AdressFilter.lesen(schlecht), schlecht);
		}
		// Liste nur mit unlesbarem Eintrag wird nicht zu "alle"
		assertFalse(AdressFilter.passt(List.of(""), "mc.example.org"));
	}

	@Test
	void nichtLesbareServerAdresseTrifftNichtBeiGefilterterListe() {
		assertFalse(AdressFilter.passt(List.of("a.example"), null));
		assertFalse(AdressFilter.passt(List.of("a.example"), ""));
	}

	@Test
	void umlauteWerdenWieEingegebenVerglichen() {
		assertTrue(AdressFilter.passt(List.of("MÜNCHEN.example"), "münchen.example"));
	}
}
