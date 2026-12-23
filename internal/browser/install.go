package browser

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

const (
	// HostName is the name the extension connects to (see extension/background.js).
	HostName = "com.kairos.host"
	// ExtensionID follows from "key" in extension/manifest.json. Only this
	// extension may talk to Kairos.
	ExtensionID = "hegpmkahfkefmbckocmhdnlhmmcfejkm"
	// Origin is what the browser passes as the first argument when it starts Kairos.
	Origin = "chrome-extension://" + ExtensionID + "/"
)

// Settings remembers where `kairos browser install` ran. Kairos can look for its
// data from the current directory, and the browser starts it somewhere else.
type Settings struct {
	WorkDir string `json:"work_dir"`
}

func dataDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "kairos-browser"), nil
}

func LoadSettings() (*Settings, error) {
	dir, err := dataDir()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return nil, err
	}
	var settings Settings
	return &settings, json.Unmarshal(data, &settings)
}

// Install registers exe with Chrome, Edge and Chromium for the current user.
func Install(exe, workDir string) error {
	dir, err := dataDir()
	if err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "settings.json"), Settings{WorkDir: workDir}); err != nil {
		return err
	}
	manifest := map[string]interface{}{
		"name":            HostName,
		"description":     "Kairos work hours",
		"path":            exe,
		"type":            "stdio",
		"allowed_origins": []string{Origin},
	}

	if runtime.GOOS == "windows" {
		path := filepath.Join(dir, HostName+".json")
		if err := writeJSON(path, manifest); err != nil {
			return err
		}
		for _, key := range registryKeys() {
			if out, err := exec.Command("reg", "add", key, "/ve", "/t", "REG_SZ", "/d", path, "/f").CombinedOutput(); err != nil {
				return fmt.Errorf("could not register with the browser: %s", out)
			}
		}
		return nil
	}

	dirs, err := hostDirs()
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if err := writeJSON(filepath.Join(d, HostName+".json"), manifest); err != nil {
			return err
		}
	}
	return nil
}

// Uninstall undoes Install. It leaves the work hours alone.
func Uninstall() error {
	dir, err := dataDir()
	if err != nil {
		return err
	}
	files := []string{filepath.Join(dir, "settings.json"), filepath.Join(dir, HostName+".json")}
	if runtime.GOOS == "windows" {
		for _, key := range registryKeys() {
			if exec.Command("reg", "query", key).Run() != nil {
				continue // not registered
			}
			if out, err := exec.Command("reg", "delete", key, "/f").CombinedOutput(); err != nil {
				return fmt.Errorf("could not unregister from the browser: %s", out)
			}
		}
	} else {
		dirs, err := hostDirs()
		if err != nil {
			return err
		}
		for _, d := range dirs {
			files = append(files, filepath.Join(d, HostName+".json"))
		}
	}
	for _, file := range files {
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func registryKeys() []string {
	var keys []string
	for _, vendor := range []string{`Google\Chrome`, `Microsoft\Edge`, `Chromium`} {
		keys = append(keys, `HKCU\Software\`+vendor+`\NativeMessagingHosts\`+HostName)
	}
	return keys
}

func hostDirs() ([]string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	names := []string{"google-chrome", "microsoft-edge", "chromium"}
	if runtime.GOOS == "darwin" {
		names = []string{"Google/Chrome", "Microsoft Edge", "Chromium"}
	}
	var dirs []string
	for _, name := range names {
		dirs = append(dirs, filepath.Join(base, name, "NativeMessagingHosts"))
	}
	return dirs, nil
}

func writeJSON(path string, value interface{}) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}
