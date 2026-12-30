//go:build !windows

package privatefile

import (
	"fmt"
	"os"
	"syscall"
)

func CheckAccess(path string, info os.FileInfo, ancestor bool) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || (st.Uid != 0 && st.Uid != uint32(os.Geteuid())) {
		return fmt.Errorf("untrusted owner of %q", path)
	}
	// A sticky parent such as /tmp protects a child whose owner we already checked.
	if info.Mode().Perm()&0022 != 0 && !(ancestor && info.Mode()&os.ModeSticky != 0) {
		return fmt.Errorf("other users can change %q", path)
	}
	return checkACL(path)
}
