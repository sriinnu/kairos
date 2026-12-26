package browser

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func checkAccess(path string, info os.FileInfo, ancestor bool) error {
	attrs, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || attrs.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("cannot use a reparse point at %q", path)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	return checkWindowsAccess(path, sd, user.User.Sid, ancestor)
}

func checkWindowsAccess(path string, sd *windows.SECURITY_DESCRIPTOR, user *windows.SID, ancestor bool) error {
	trusted := func(sid *windows.SID) bool {
		if sid == nil {
			return false
		}
		if sid.Equals(user) || sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
			return true
		}
		// Windows can assign ownership of system folders to TrustedInstaller.
		name, domain, _, err := sid.LookupAccount("")
		return err == nil && domain == "NT SERVICE" && name == "TrustedInstaller"
	}
	owner, _, err := sd.Owner()
	if err != nil || !trusted(owner) {
		return fmt.Errorf("untrusted owner of %q", path)
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return fmt.Errorf("missing access controls on %q", path)
	}
	// An ancestor may let users create siblings, but never replace this child.
	const deleteChild = 0x40
	mask := windows.ACCESS_MASK(windows.GENERIC_ALL | windows.GENERIC_WRITE | windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER | deleteChild)
	if !ancestor {
		mask |= windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | windows.FILE_WRITE_EA | windows.FILE_WRITE_ATTRIBUTES
	}
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return err
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || (ace.Mask&mask != 0 && !trusted((*windows.SID)(unsafe.Pointer(&ace.SidStart)))) {
			return fmt.Errorf("cannot verify exclusive write access to %q", path)
		}
	}
	return nil
}
