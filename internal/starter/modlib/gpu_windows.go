package modlib

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"syscall"
)

// StandardGPUAbfrage fragt Win32_VideoController über PowerShell ab (ohne
// Fenster; die Frist setzt ErkenneGPU über ctx).
func StandardGPUAbfrage(ctx context.Context) ([]string, error) {
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
		"[Console]::OutputEncoding=[Text.Encoding]::UTF8; Get-CimInstance Win32_VideoController | ForEach-Object { $_.Name }")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	var namen []string
	for _, z := range strings.Split(out.String(), "\n") {
		if z = strings.TrimSpace(z); z != "" {
			namen = append(namen, z)
		}
	}
	return namen, nil
}
