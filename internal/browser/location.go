package browser

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// The browser reopens these paths after installation. Check the directories
// that could replace them as well as the files that are there today.
func checkInstallation(exe string) error {
	if !filepath.IsAbs(exe) || filepath.Clean(exe) != exe {
		return fmt.Errorf("expected an absolute program path")
	}
	if err := checkDirectories(filepath.Dir(exe)); err != nil {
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
		return checkAccess(path, info, false)
	}); err != nil {
		return err
	}
	return checkProgramFile(filepath.Join(ext, "manifest.json"))
}

func checkProgramFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected a regular file at %q", path)
	}
	return checkAccess(path, info, false)
}

func checkDirectories(dir string) error {
	for path := dir; ; path = filepath.Dir(path) {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("expected a directory without links at %q", path)
		}
		if err := checkAccess(path, info, path != dir); err != nil {
			return err
		}
		if filepath.Dir(path) == path {
			return nil
		}
	}
}
