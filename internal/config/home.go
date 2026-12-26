package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/kairos/internal/privatefile"
)

// The installers put this file next to the program. Kairos then keeps the hours
// in a folder of the user, apart from the program, so that updating or removing
// the program can't touch them. Without the file, the hours are next to the
// program or in the current directory, as they always were.
const installedMark = "installed.txt"

// hoursFile is in the home folder when the hours are somewhere else. It holds the
// path of the folder that has .kairos in it.
const hoursFile = "hours-folder.txt"

// IsInstalled reports whether the program in dir was put there by an installer.
func IsInstalled(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, installedMark))
	return err == nil
}

// Installed is IsInstalled for the running program.
func Installed() bool {
	exe, err := os.Executable()
	return err == nil && IsInstalled(filepath.Dir(exe))
}

// Home is where an installed Kairos keeps what belongs to the user. It stays when
// Kairos is removed.
func Home() (string, error) {
	if runtime.GOOS == "windows" {
		// Not the roaming folder: a database shouldn't be copied at every sign-in.
		if dir := os.Getenv("LocalAppData"); dir != "" {
			return filepath.Join(dir, "Kairos"), nil
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Kairos"), nil
}

// HoursFolder is the folder that holds .kairos for an installed Kairos. A chosen
// folder that is gone is an error: an empty new one would look like lost hours.
func HoursFolder() (string, error) {
	home, err := Home()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(home, hoursFile))
	if os.IsNotExist(err) {
		return home, nil
	}
	if err != nil {
		return "", err
	}
	folder := strings.TrimSpace(string(data))
	if _, err := os.Stat(filepath.Join(folder, ".kairos")); err != nil {
		return folder, fmt.Errorf("the folder with your hours can't be found: %s. If it was moved, write its new place into %s", folder, filepath.Join(home, hoursFile))
	}
	return folder, nil
}

// UseHoursIn makes an installed Kairos use the hours in a folder, where they are.
func UseHoursIn(folder string) error {
	home, err := Home()
	if err != nil {
		return err
	}
	if err := privatefile.EnsureDirectory(home); err != nil {
		return err
	}
	return privatefile.Write(filepath.Join(home, hoursFile), folder+"\n")
}

// FindHours returns the folder whose hours a Kairos that isn't installed uses,
// when its program is in exeDir and it runs in workDir.
func FindHours(exeDir, workDir string) (string, bool) {
	root := projectRootFrom([]string{exeDir, workDir})
	_, err := os.Stat(filepath.Join(root, ".kairos"))
	return root, err == nil
}
