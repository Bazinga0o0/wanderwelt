package fenster

import "github.com/Bazinga0o0/wanderwelt/internal/starter/fensterapi"

// spielenKnopf: Beschriftung und Klickbarkeit des Knopfs auf der Karte
// „HOST“, der die Aktion „play“ auslöst. Hostet niemand (oder ist der Status
// noch unbekannt), heißt er „Hosten starten“, hostet jemand, „Mitspielen“ –
// „Hosten starten“ ist also nie klickbar, solange jemand hostet. Gesperrt ist
// er wie bisher, solange eine andere Aktion oder eine Anfrage des Fensters
// läuft (außer beim Hosten und bei der Bewerbung nach der Wartung).
//
// Wurde zwischen Statusabfrage und Klick jemand anderes zum Host, wirkt der
// Klick auf „Hosten starten“ als Mitspielen: Das Fenster schickt wie immer
// „play“, der Koordinator entscheidet.
func spielenKnopf(z *fensterapi.Zustand, wartet bool) (label string, frei bool) {
	label, _ = fensterapi.SpielenText(z.Status)
	frei = !wartet && (z.Busy == "" || z.Hosting || z.Busy == fensterapi.FortsetzenBusy)
	return label, frei
}
