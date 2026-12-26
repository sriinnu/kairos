package config

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/kairos/internal/privatefile"
)

// Pin the directory for the whole read/modify/rename. A path swap must not
// redirect either the temporary file or its cleanup to a different directory.
func configDir(path string) (*os.Root, error) {
	dir := filepath.Dir(path)
	before, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() {
		return nil, errors.New("config directory must be a real directory")
	}
	if err := privatefile.CheckDataDirectory(dir); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || !os.SameFile(before, info) {
		root.Close()
		return nil, errors.New("unsafe config directory; check ownership and write permissions")
	}
	return root, nil
}

func readPrivateConfig(path string) ([]byte, error) {
	dir, err := configDir(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	data, _, err := readConfigAt(dir, filepath.Base(path))
	return data, err
}

func readConfigAt(dir *os.Root, name string) ([]byte, os.FileInfo, error) {
	before, err := dir.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errors.New("config.yaml must be a regular file, not a symlink")
	}
	f, err := dir.OpenFile(name, os.O_RDONLY|privatefile.OpenFlags, 0)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) || !info.Mode().IsRegular() {
		return nil, nil, errors.New("config.yaml changed while opening it")
	}
	if err := privatefile.Restrict(f, info); err != nil {
		return nil, nil, err
	}
	data, err := io.ReadAll(f)
	return data, info, err
}

func replacePrivateConfig(dir *os.Root, name string, previous os.FileInfo, data []byte) error {
	temp := ".config-" + rand.Text() + ".tmp"
	f, err := dir.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if f != nil {
			f.Close()
		}
		dir.Remove(temp)
	}()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := privatefile.Restrict(f, info); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	err = f.Close()
	f = nil
	if err != nil {
		return err
	}
	// Detect a stale edit, including another process replacing the original.
	current, err := dir.Lstat(name)
	if previous == nil {
		if !os.IsNotExist(err) {
			return errors.New("config.yaml appeared while saving; retry the change")
		}
	} else if err != nil || !os.SameFile(previous, current) ||
		previous.Size() != current.Size() || !previous.ModTime().Equal(current.ModTime()) {
		return errors.New("config.yaml changed while saving; retry the change")
	}
	return dir.Rename(temp, name)
}
