//go:build windows

package winsys

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
)

// FirewallRegelDa fragt per netsh (ohne Adminrechte), ob die Regel
// „wanderwelt LAN“ schon besteht: Exitcode 0 heißt ja.
func FirewallRegelDa() bool {
	cmd := exec.Command("netsh", "advfirewall", "firewall", "show", "rule", "name="+FirewallRegelName)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd.Run() == nil
}

// FirewallRegelAnlegen legt die Regel erhöht an (UAC-Abfrage). Bricht der
// Nutzer die Abfrage ab oder schlägt netsh fehl, kommt ein Fehler.
func FirewallRegelAnlegen() error {
	args := fmt.Sprintf(`advfirewall firewall add rule name="%s" dir=in action=allow protocol=TCP localport=%s profile=any remoteip=localsubnet`,
		FirewallRegelName, firewallPort)
	// Start-Process: -ArgumentList als ein String in einfachen Anführungszeichen,
	// die doppelten Anführungszeichen bleiben für netsh erhalten.
	ps := fmt.Sprintf(`$ErrorActionPreference='Stop'; $p = Start-Process netsh -ArgumentList '%s' -Verb RunAs -Wait -WindowStyle Hidden -PassThru; exit $p.ExitCode`,
		strings.ReplaceAll(args, "'", "''"))
	cmd := exec.Command("powershell", "-NoProfile", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("Firewall-Regel anlegen: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
