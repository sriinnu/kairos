package privatefile

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

const OpenFlags = 0

// Windows inherits ACLs from the directory. chmod cannot enforce privacy.
func SafeDirectory(os.FileInfo) bool { return true }

func restrictDirectory(*os.File, os.FileInfo) error { return nil }

func Restrict(f *os.File, info os.FileInfo) error {
	return checkOwner(f, info)
}

func checkOwner(f *os.File, _ os.FileInfo) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
		return err
	}
	if info.NumberOfLinks != 1 || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("file must not be a link or reparse point")
	}
	return nil
}
