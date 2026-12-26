// Package privatefile protects Kairos-owned files without changing parent folders selected by the user.
package privatefile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Dir is only for folders owned by Kairos.
func Dir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	f, info, err := openChecked(path, os.ModeDir)
	if err != nil {
		return err
	}
	defer f.Close()
	return restrictDirectory(f, info)
}

// Tighten restricts an existing data file using its open handle.
func Tighten(path string) error {
	f, info, err := openChecked(path, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return Restrict(f, info)
}

// OpenRegular opens a restore source without changing the source permissions.
func OpenRegular(path string) (*os.File, error) {
	f, _, err := openChecked(path, 0)
	return f, err
}

func openChecked(path string, kind os.FileMode) (*os.File, os.FileInfo, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if before.Mode().Type() != kind {
		return nil, nil, fmt.Errorf("unexpected file type at %s", path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|OpenFlags, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, before) {
		f.Close()
		return nil, nil, fmt.Errorf("%s changed while opening", path)
	}
	return f, info, nil
}

// Stage makes a private copy beside its destination. The caller must rename or remove it.
func Stage(path string, src io.Reader) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".kairos-*.part")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, src)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func Write(path, content string) error {
	part, err := Stage(path, strings.NewReader(content))
	if err != nil {
		return err
	}
	defer os.Remove(part)
	return os.Rename(part, path)
}
