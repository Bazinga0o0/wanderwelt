package winsys

import "time"

// FirewallRegelName ist der Name der eingehenden Firewall-Regel, die anderen
// PCs im selben Netz den Zugang zum Minecraft-Server dieses PCs erlaubt.
const FirewallRegelName = "wanderwelt LAN"

// firewallPort ist der Minecraft-Port, den die Regel freigibt.
const firewallPort = "25565"

// firewallPause: So lange nach einer abgelehnten UAC-Abfrage wird nicht neu
// gefragt.
const firewallPause = 30 * 24 * time.Hour

// firewallFragen sagt, ob der Starter jetzt nach der Firewall-Regel fragen
// darf: nicht, wenn die UAC-Abfrage vor weniger als 30 Tagen abgelehnt wurde.
// Die Nullzeit bedeutet „nie abgelehnt“.
func firewallFragen(jetzt, abgelehnt time.Time) bool {
	if abgelehnt.IsZero() {
		return true
	}
	return jetzt.Sub(abgelehnt) >= firewallPause
}

// FirewallFragen ist firewallFragen für andere Pakete.
func FirewallFragen(jetzt, abgelehnt time.Time) bool { return firewallFragen(jetzt, abgelehnt) }
