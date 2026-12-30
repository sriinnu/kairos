//go:build !windows

package core

import "syscall"

const (
	familyUnsupported   = syscall.EAFNOSUPPORT
	protocolUnsupported = syscall.EPROTONOSUPPORT
	addressUnavailable  = syscall.EADDRNOTAVAIL
)
