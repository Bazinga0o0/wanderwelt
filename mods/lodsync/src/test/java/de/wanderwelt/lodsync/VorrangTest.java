package de.wanderwelt.lodsync;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import org.junit.jupiter.api.Test;

class VorrangTest {
	@Test
	void unbekannterChunkDarfEingespeistWerden() {
		Vorrang v = new Vorrang();
		assertTrue(v.darfEinspeisen(10, 20, 1000));
		assertEquals(Vorrang.NIE, v.zuletztLive(10, 20));
	}

	@Test
	void gradeGeladenerChunkWirdNieEingespeist() {
		Vorrang v = new Vorrang();
		v.liveGeladen(1, 2, 100);
		assertFalse(v.darfEinspeisen(1, 2, 5000), "auch ein viel neuerer Quellstand nicht, solange live geladen");
		assertTrue(v.istGeradeGeladen(1, 2));
	}

	@Test
	void nurNeuererQuellstandNachLiveSehen() {
		Vorrang v = new Vorrang();
		v.liveGeladen(1, 2, 100);
		v.liveEntladen(1, 2, 150);
		assertFalse(v.darfEinspeisen(1, 2, 100), "aelter als Live-Stand");
		assertFalse(v.darfEinspeisen(1, 2, 150), "gleich alt wie Live-Stand (strikt neuer verlangt)");
		assertTrue(v.darfEinspeisen(1, 2, 151));
	}

	@Test
	void ladeZeitZaehltAuchOhneEntladen() {
		Vorrang v = new Vorrang();
		v.liveGeladen(0, 0, 500);
		v.liveEntladen(0, 0, 500);
		assertFalse(v.darfEinspeisen(0, 0, 499));
		assertFalse(v.darfEinspeisen(0, 0, 500));
		assertTrue(v.darfEinspeisen(0, 0, 501));
	}

	@Test
	void liveZeitGehtNieZurueck() {
		Vorrang v = new Vorrang();
		v.liveGeladen(0, 0, 500);
		v.liveGeladen(0, 0, 300); // Uhr springt oder verspaetetes Ereignis
		assertEquals(500, v.zuletztLive(0, 0));
	}

	@Test
	void derselbeQuellstandWirdNichtZweimalEingespeist() {
		Vorrang v = new Vorrang();
		assertTrue(v.darfEinspeisen(3, 4, 700));
		v.eingespeist(3, 4, 700);
		assertFalse(v.darfEinspeisen(3, 4, 700));
		assertFalse(v.darfEinspeisen(3, 4, 699));
		assertTrue(v.darfEinspeisen(3, 4, 701), "neuerer Stand derselben Quelle kommt wieder durch");
	}

	@Test
	void negativeKoordinatenSindEigenstaendig() {
		Vorrang v = new Vorrang();
		v.liveGeladen(-1, 5, 100);
		assertFalse(v.darfEinspeisen(-1, 5, 50));
		assertTrue(v.darfEinspeisen(5, -1, 50));
		assertTrue(v.darfEinspeisen(1, 5, 50));
		assertNotEquals(Vorrang.schluessel(-1, 0), Vorrang.schluessel(0, -1));
		assertNotEquals(Vorrang.schluessel(0, -1), Vorrang.schluessel(-1, -1));
		assertNotEquals(Vorrang.schluessel(1, 0), Vorrang.schluessel(0, 1));
	}

	@Test
	void eingespeistVergessenLaesstLiveStaendeStehen() {
		Vorrang v = new Vorrang();
		v.eingespeist(1, 1, 500);
		assertFalse(v.darfEinspeisen(1, 1, 400));
		v.liveEntladen(2, 2, 900);
		v.eingespeist(2, 2, 800);
		v.eingespeistVergessen();
		assertTrue(v.darfEinspeisen(1, 1, 400), "aelterer Stand nach einem anderen Verlauf wieder erlaubt");
		assertFalse(v.darfEinspeisen(2, 2, 850), "was der Client live gesehen hat, bleibt maßgeblich");
	}

	@Test
	void zuruecksetzenVergisstAlles() {
		Vorrang v = new Vorrang();
		v.liveGeladen(1, 1, 100);
		v.eingespeist(2, 2, 100);
		v.zuruecksetzen();
		assertTrue(v.darfEinspeisen(1, 1, 1));
		assertTrue(v.darfEinspeisen(2, 2, 100));
		assertFalse(v.istGeradeGeladen(1, 1));
	}

	@Test
	void entladenOhneVorherigesLadenMerktDieZeit() {
		Vorrang v = new Vorrang();
		v.liveEntladen(7, 7, 400);
		assertFalse(v.darfEinspeisen(7, 7, 400));
		assertTrue(v.darfEinspeisen(7, 7, 401));
	}
}
