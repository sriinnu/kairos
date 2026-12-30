//go:build unix

package privatefile

import (
	"errors"
	"os"
	"syscall"
)

// A FIFO substituted after Lstat must not block the caller.
const OpenFlags = syscall.O_NONBLOCK | syscall.O_NOFOLLOW

func makeDirectory(path string) error {
	return os.Mkdir(path, 0700)
}

// Create exclusively creates a private file.
func Create(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
}

func checkDataDirectory(_ *os.File, info os.FileInfo) error {
	if int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() || info.Mode().Perm()&0022 != 0 {
		return errors.New("unsafe data directory; check ownership and write permissions")
	}
	return nil
}

func restrictDirectory(f *os.File, info os.FileInfo) error {
	if err := checkDataDirectory(f, info); err != nil {
		return err
	}
	if info.Mode().Perm() != 0700 {
		if err := f.Chmod(0700); err != nil {
			return err
		}
		after, err := f.Stat()
		if err != nil || after.Mode().Perm() != 0700 {
			return errors.New("data directory does not support owner-only permissions")
		}
	}
	return nil
}

func checkOwner(_ *os.File, info os.FileInfo) error {
	stat := info.Sys().(*syscall.Stat_t)
	if int(stat.Uid) != os.Geteuid() || stat.Nlink != 1 {
		return errors.New("file must be owned by this user and have no hard links")
	}
	return nil
}

func Restrict(f *os.File, info os.FileInfo) error {
	if err := checkOwner(f, info); err != nil {
		return err
	}
	const permissions = os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky
	if info.Mode()&permissions != 0600 {
		if err := f.Chmod(0600); err != nil {
			return errors.New("could not restrict file to owner read/write")
		}
		after, err := f.Stat()
		if err != nil || after.Mode()&permissions != 0600 {
			return errors.New("file does not support owner-only permissions")
		}
	}
	return nil
}
