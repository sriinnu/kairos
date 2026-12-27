package privatefile

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// getattrlist with just ATTR_CMN_EXTENDED_SECURITY returns a length, one
// attrreference and a kauth_filesec in native byte order (sys/attr.h, sys/kauth.h).
type macSecurity struct {
	size, offset, length uint32
	magic                uint32
	owner, group         [16]byte
	count, flags         uint32
	entries              [128]struct {
		principal     [16]byte
		flags, rights uint32
	}
}

func checkACL(path string) error {
	const (
		extendedSecurity = 0x00400000
		noFollow         = 0x01
		reportFullSize   = 0x04
	)
	name, err := syscall.BytePtrFromString(path)
	if err != nil {
		return err
	}
	attrs := unix.Attrlist{Bitmapcount: 5, Commonattr: extendedSecurity}
	var security macSecurity
	_, _, errno := syscall.Syscall6(syscall.SYS_GETATTRLIST,
		uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&attrs)),
		uintptr(unsafe.Pointer(&security)), unsafe.Sizeof(security), noFollow|reportFullSize, 0)
	if errno != 0 {
		return fmt.Errorf("cannot read macOS ACL at %q: %w", path, errno)
	}
	if err := security.check(); err != nil {
		return fmt.Errorf("unsafe macOS ACL at %q: %w", path, err)
	}
	return nil
}

func (s *macSecurity) check() error {
	const (
		fileSecMagic = 0x012cc16d
		noACL        = ^uint32(0)
		kindMask     = 0xf
		permit       = 1
		deny         = 2
		fileInherit  = 1 << 5
		readData     = 1 << 1
		// Read/list, execute/search, read attributes, extended attributes, ACL and synchronize.
		readOnly = readData | 1<<3 | 1<<7 | 1<<9 | 1<<11 | 1<<20
	)
	if s.size < 12 || s.offset != 8 || s.length != s.size-12 {
		return errors.New("invalid security attribute")
	}
	if s.length == 0 {
		return nil
	}
	if s.length < 44 || s.magic != fileSecMagic {
		return errors.New("invalid security descriptor")
	}
	if s.count == noACL && s.length == 44 {
		return nil
	}
	if s.count > uint32(len(s.entries)) || s.length != 44+24*s.count {
		return errors.New("invalid ACL entry count")
	}
	// A deny cannot add rights. Reject modifying grants even when another
	// entry might mask them for some group members, including inherited grants.
	for _, entry := range s.entries[:s.count] {
		switch entry.flags & kindMask {
		case deny:
			continue
		case permit:
			if entry.rights&^readOnly != 0 {
				return errors.New("entry permits changes")
			}
			if entry.flags&fileInherit != 0 && entry.rights&readData != 0 {
				return errors.New("new private files could inherit read access")
			}
		default:
			return errors.New("unknown ACL entry type")
		}
	}
	return nil
}
