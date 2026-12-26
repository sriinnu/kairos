package privatefile

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const OpenFlags = 0

// Supply the protected DACL at creation so an inherited grant cannot expose
// the file between creation and the first write.
func privateAttributes(directory bool) (*windows.SecurityAttributes, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	flags := ""
	if directory {
		flags = "OICI"
	}
	allow := "(A;" + flags + ";FA;;;"
	sd, err := windows.SecurityDescriptorFromString("D:P" + allow + user.User.Sid.String() + ")" + allow + "SY)" + allow + "BA)")
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

func makeDirectory(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sa, err := privateAttributes(true)
	if err != nil {
		return err
	}
	if err := windows.CreateDirectory(p, sa); err != nil {
		return &os.PathError{Op: "mkdir", Path: path, Err: err}
	}
	return nil
}

// Create exclusively creates a private file.
func Create(path string) (*os.File, error) {
	if err := CheckDirectory(filepath.Dir(path)); err != nil {
		return nil, err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	sa, err := privateAttributes(false)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE|windows.FILE_READ_ATTRIBUTES|windows.READ_CONTROL, windows.FILE_SHARE_READ, sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "create", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(h), path)
	if err := checkHandle(f, false); err != nil {
		f.Close()
		os.Remove(path)
		return nil, err
	}
	return f, nil
}

func checkDataDirectory(f *os.File, _ os.FileInfo) error {
	return checkHandle(f, true)
}

func restrictDirectory(f *os.File, info os.FileInfo) error {
	return checkDataDirectory(f, info)
}

// Reject unsafe existing ACLs without rewriting permissions on user files.
func Restrict(f *os.File, _ os.FileInfo) error {
	return checkHandle(f, false)
}

func checkOwner(f *os.File, info os.FileInfo) error {
	return Restrict(f, info)
}

func checkHandle(f *os.File, directory bool) error {
	h := windows.Handle(f.Fd())
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if (!directory && info.NumberOfLinks != 1) || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("file must not be a link or reparse point")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	return checkWindowsAccess(f.Name(), sd, user.User.Sid, private)
}
