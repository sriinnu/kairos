package core

import "golang.org/x/sys/windows"

// Winsock returns WSA codes, distinct from the Unix errno values in syscall.
const (
	familyUnsupported   = windows.WSAEAFNOSUPPORT
	protocolUnsupported = windows.WSAEPROTONOSUPPORT
	addressUnavailable  = windows.WSAEADDRNOTAVAIL
)
