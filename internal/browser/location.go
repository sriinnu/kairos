package browser

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/kairos"
	"github.com/kairos/internal/privatefile"
)

// The browser reopens these paths after installation. Check the directories
// that could replace them as well as the files that are there today.
func checkInstallation(exe string) error {
	if !filepath.IsAbs(exe) || filepath.Clean(exe) != exe {
		return fmt.Errorf("expected an absolute program path")
	}
	if err := privatefile.CheckDirectory(filepath.Dir(exe)); err != nil {
		return err
	}
	if err := checkProgramFile(exe); err != nil {
		return err
	}
	ext := filepath.Join(filepath.Dir(exe), "extension")
	if err := filepath.WalkDir(ext, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("unexpected file or link %q", path)
		}
		if err := privatefile.CheckAccess(path, info, false); err != nil {
			return err
		}
		if info.IsDir() || path == filepath.Join(ext, pairingFile) || d.Name() == ".DS_Store" {
			return nil
		}
		name, err := filepath.Rel(filepath.Dir(exe), path)
		if err != nil {
			return err
		}
		want, err := kairos.Extension.ReadFile(filepath.ToSlash(name))
		if err != nil || info.Size() != int64(len(want)) {
			return fmt.Errorf("unexpected extension file %q", name)
		}
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			return fmt.Errorf("extension file %q differs from this build", name)
		}
		return nil
	}); err != nil {
		return err
	}
	return fs.WalkDir(kairos.Extension, "extension", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return checkProgramFile(filepath.Join(filepath.Dir(exe), name))
	})
}

func checkProgramFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected a regular file at %q", path)
	}
	return privatefile.CheckAccess(path, info, false)
}
