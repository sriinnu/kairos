//go:build unix

package config

import (
	"errors"
	"os"
	"syscall"
)

// A FIFO substituted after Lstat must not block the caller.
const configOpenFlags = syscall.O_NONBLOCK

func privateDirectory(info os.FileInfo) bool {
	return int(info.Sys().(*syscall.Stat_t).Uid) == os.Geteuid() && info.Mode().Perm()&0022 == 0
}

func restrictConfigFile(f *os.File, info os.FileInfo) error {
	stat := info.Sys().(*syscall.Stat_t)
	if int(stat.Uid) != os.Geteuid() || stat.Nlink != 1 {
		return errors.New("config.yaml must be owned by this user and have no hard links")
	}
	const permissions = os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky
	if info.Mode()&permissions != 0600 {
		if err := f.Chmod(0600); err != nil {
			return errors.New("could not restrict config.yaml to owner read/write")
		}
		after, err := f.Stat()
		if err != nil || after.Mode()&permissions != 0600 {
			return errors.New("config.yaml does not support owner-only permissions")
		}
	}
	return nil
}
