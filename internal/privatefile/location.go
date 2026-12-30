package privatefile

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// CheckDirectory verifies each component before relying on a path that
// another process (the browser or SQLite) will reopen by name.
func CheckDirectory(dir string) error {
	return walkDirectory(dir, false)
}

// EnsureDirectory creates missing components without changing the permissions
// of an existing folder chosen by the user.
func EnsureDirectory(dir string) error {
	return walkDirectory(dir, true)
}

func walkDirectory(dir string, create bool) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	// macOS supplies /var and /tmp as fixed aliases into /private.
	if runtime.GOOS == "darwin" && (strings.HasPrefix(dir, "/var/") || strings.HasPrefix(dir, "/tmp/")) {
		dir = "/private" + dir
	}
	var paths []string
	for path := dir; ; path = filepath.Dir(path) {
		paths = append(paths, path)
		if path == filepath.Dir(path) {
			break
		}
	}
	for i := len(paths) - 1; i >= 0; i-- {
		path := paths[i]
		info, err := os.Lstat(path)
		if create && os.IsNotExist(err) {
			if err := makeDirectory(path); err != nil && !os.IsExist(err) {
				return err
			}
			info, err = os.Lstat(path)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("expected a directory without links at %q", path)
		}
		if err := CheckAccess(path, info, i > 0); err != nil {
			return err
		}
	}
	return nil
}
