// Package privatefile protects Kairos-owned files without changing parent folders selected by the user.
package privatefile

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// CheckDataDirectory validates a user-selected data folder without changing it.
func CheckDataDirectory(path string) error {
	if err := CheckDirectory(path); err != nil {
		return err
	}
	f, info, err := openChecked(path, os.ModeDir)
	if err != nil {
		return err
	}
	defer f.Close()
	return checkDataDirectory(f, info)
}

// Dir is only for folders owned by Kairos.
func Dir(path string) error {
	if err := EnsureDirectory(path); err != nil {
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
	return stage(path, func(w io.Writer) error {
		_, err := io.Copy(w, src)
		return err
	})
}

func stage(path string, write func(io.Writer) error) (string, error) {
	f, err := Create(filepath.Join(filepath.Dir(path), ".kairos-"+rand.Text()+".part"))
	if err != nil {
		return "", err
	}
	err = write(f)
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
	return WriteReport(path, func(w io.Writer) error {
		_, err := io.WriteString(w, content)
		return err
	})
}

// WriteReport publishes a completed private file without truncating the old one.
func WriteReport(path string, write func(io.Writer) error) error {
	f, info, err := openChecked(path, 0)
	if err == nil {
		err = checkOwner(f, info)
		f.Close()
		if err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	part, err := stage(path, write)
	if err != nil {
		return err
	}
	defer os.Remove(part)
	return os.Rename(part, path)
}
