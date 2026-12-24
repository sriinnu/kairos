package config

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

const configOpenFlags = 0

// Windows inherits ACLs from the directory. chmod cannot enforce privacy.
func privateDirectory(os.FileInfo) bool { return true }

func restrictConfigFile(f *os.File, _ os.FileInfo) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
		return err
	}
	if info.NumberOfLinks != 1 || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("config.yaml must not be a link or reparse point")
	}
	return nil
}
