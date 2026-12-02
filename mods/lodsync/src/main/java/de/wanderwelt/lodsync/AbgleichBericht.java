package de.wanderwelt.lodsync;

import java.util.ArrayList;
import java.util.List;

/** Zaehler und Meldungen eines Abgleichs (nur vom Arbeitsfaden des Laufs beschrieben). */
public final class AbgleichBericht {
	public int regionenGesamt;
	public int regionenGeholt;
	public int regionenUebersprungen;
	public int regionenFehler;
	/** Anfragen an den Dienst (inklusive Wiederholungen). */
	public int anfragen;
	public int wiederholungen;
	/** Gelesene Nutzbytes der Antworten. */
	public long bytes;
	/** Zeit, die in Lesezugriffen auf das Netz verbracht wurde (Naeherung der reinen Uebertragungszeit). */
	public long netzNs;
	/** Datensaetze, die die Quelle gesehen hat (auch die, die nicht eingespeist werden). */
	public int chunksGesehen;
	/** Davon dem Empfaenger uebergeben. */
	public int chunksUebergeben;
	/** Von der Vorrangregel abgelehnt. */
	public int chunksAbgelehnt;
	/** Nicht lesbar (nur Ordnerquelle). */
	public int chunksUnlesbar;
	/** Der Lauf wurde vorzeitig beendet (Hoechstzahl, Abbruch, Levelwechsel). */
	public boolean gestoppt;
	/** Warum nichts oder nicht alles geholt wurde (Datenversion, Token, Dienst nicht erreichbar ...); sonst null. */
	public String abbruch;
	/** Die Datenversion des Dienstes passt nicht zum Client: der Lauf hat bewusst nichts eingespeist. */
	public boolean datenversionFalsch;
	/** Laengste Zeit, die eine Regionsantwort offen war (Anfrage bis Antwort geschlossen): so lange hielt der Dienst den Platz. */
	public long platzNsMax;
	/** Summe der Zeiten, in denen Regionsantworten offen waren. */
	public long platzNsSumme;
	/** Hoechste Zahl Nutzbytes, die gleichzeitig im Puffer lagen. */
	public long pufferSpitze;
	public final List<String> meldungen = new ArrayList<>();

	/** Uebernimmt die Zaehler und Meldungen eines Teilberichts (Download einer Region, in eigenem Faden gefuehrt). */
	void uebernehmen(AbgleichBericht o) {
		anfragen += o.anfragen;
		wiederholungen += o.wiederholungen;
		bytes += o.bytes;
		netzNs += o.netzNs;
		chunksGesehen += o.chunksGesehen;
		chunksAbgelehnt += o.chunksAbgelehnt;
		platzNsMax = Math.max(platzNsMax, o.platzNsMax);
		platzNsSumme += o.platzNsSumme;
		meldungen.addAll(o.meldungen);
	}

	public String zusammenfassung() {
		StringBuilder sb = new StringBuilder();
		sb.append("Regionen ").append(regionenGesamt).append(" (geholt ").append(regionenGeholt)
			.append(", unveraendert uebersprungen ").append(regionenUebersprungen)
			.append(", Fehler ").append(regionenFehler).append("), Datensaetze ").append(chunksGesehen)
			.append(" (uebergeben ").append(chunksUebergeben).append(", Vorrang abgelehnt ").append(chunksAbgelehnt);
		if (chunksUnlesbar > 0) {
			sb.append(", unlesbar ").append(chunksUnlesbar);
		}
		sb.append(')');
		if (anfragen > 0) {
			sb.append(", ").append(anfragen).append(" Anfragen (").append(wiederholungen).append(" Wiederholungen), ")
				.append(bytes).append(" Bytes, Netzzeit ").append(String.format("%.2f s", netzNs / 1e9));
			if (platzNsMax > 0) {
				sb.append(String.format(", Dienstplatz je Region hoechstens %.2f s", platzNsMax / 1e9));
			}
			if (pufferSpitze > 0) {
				sb.append(String.format(", Puffer hoechstens %.1f MB", pufferSpitze / 1e6));
			}
		}
		if (abbruch != null) {
			sb.append(", ABBRUCH: ").append(abbruch);
		}
		return sb.toString();
	}
}
