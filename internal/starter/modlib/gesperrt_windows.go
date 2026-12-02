package modlib

import (
	"errors"
	"syscall"
)

// systemGesperrt: Sperre durch ein anderes Programm (Minecraft hält die Jar
// offen): ERROR_ACCESS_DENIED, ERROR_SHARING_VIOLATION, ERROR_LOCK_VIOLATION.
func systemGesperrt(err error) bool {
	var en syscall.Errno
	if errors.As(err, &en) {
		switch en {
		case 5, 32, 33:
			return true
		}
	}
	return false
}
