package privatefile

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func CheckAccess(path string, info os.FileInfo, ancestor bool) error {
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
	access := readable
	if ancestor {
		access = parent
	}
	return checkWindowsAccess(path, sd, user.User.Sid, access)
}

// Apps in a Windows sandbox get rules for their package or capability (S-1-15-2
// and S-1-15-3), often on the whole AppData folder. Such a rule lets in no other
// account: the person who runs the app needs access of their own as well.
func isSandboxed(sid *windows.SID) bool {
	appPackages := windows.SidIdentifierAuthority{Value: [6]byte{0, 0, 0, 0, 0, 15}}
	return sid.IdentifierAuthority() == appPackages && sid.SubAuthorityCount() > 0 &&
		(sid.SubAuthority(0) == 2 || sid.SubAuthority(0) == 3)
}

type accessPolicy int

const (
	parent   accessPolicy = iota // other users may create siblings
	readable                     // browser program and extension
	private                      // data and settings, including inherited access on children
)

func checkWindowsAccess(path string, sd *windows.SECURITY_DESCRIPTOR, user *windows.SID, policy accessPolicy) error {
	trusted := func(sid *windows.SID) bool {
		if sid == nil {
			return false
		}
		if sid.Equals(user) || sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
			return true
		}
		if isSandboxed(sid) {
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
	if policy != parent {
		mask |= windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | windows.FILE_WRITE_EA | windows.FILE_WRITE_ATTRIBUTES
	}
	if policy == private {
		mask = ^windows.ACCESS_MASK(0)
	}
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return err
		}
		if ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE || (policy != private && ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0) {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return fmt.Errorf("unsupported access rule on %q", path)
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 && sid.IsWellKnown(windows.WinCreatorOwnerSid) {
			continue
		}
		if ace.Mask&mask != 0 && !trusted(sid) {
			if policy == private {
				return fmt.Errorf("other users may access %q; choose a private folder", path)
			}
			return fmt.Errorf("cannot verify exclusive write access to %q", path)
		}
	}
	return nil
}
