package browser

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/kairos/internal/privatefile"
)

const (
	// HostName is the name the extension connects to (see extension/background.js).
	HostName = "com.kairos.host"
	// ExtensionID routes native messages. The manifest key is public.
	ExtensionID = "hegpmkahfkefmbckocmhdnlhmmcfejkm"
	pairingFile = "kairos-pairing.txt"
	pairingHash = "pairing.sha256"

	// The stores give the extension IDs of their own. Each is known once the package
	// is uploaded as a draft, before anyone can install it. Fill it in then, and
	// build the installers after that.
	ChromeStoreID = ""
	EdgeStoreID   = ""

	// Version is the one in extension/manifest.json. The extension compares them.
	Version = "0.12.3"
)

// Extensions are the IDs that may talk to Kairos.
func Extensions() []string {
	ids := []string{ExtensionID}
	for _, id := range []string{ChromeStoreID, EdgeStoreID} {
		if id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func origin(id string) string { return "chrome-extension://" + id + "/" }

// CallerID returns the extension that started Kairos. The browser passes its
// address as the first argument.
func CallerID(arg string) (string, bool) {
	for _, id := range Extensions() {
		if arg == origin(id) {
			return id, true
		}
	}
	return "", false
}

// Settings remembers where `kairos browser install` ran. Kairos can look for its
// data from the current directory, and the browser starts it somewhere else.
type Settings struct {
	WorkDir string `json:"work_dir"`
	// Extension is the one that asked last, so empty until it is added.
	Extension string `json:"extension,omitempty"`
}

// SawExtension remembers which extension is in use, for `kairos dashboard`.
func (s *Settings) SawExtension(id string) error {
	if id == "" || s.Extension == id {
		return nil
	}
	dir, err := dataDir()
	if err != nil {
		return err
	}
	s.Extension = id
	return writeJSON(filepath.Join(dir, "settings.json"), s)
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

// Connected returns the program that the browser starts now.
func Connected() (exe string, ok bool) {
	var dirs []string
	if runtime.GOOS == "windows" {
		if dir, err := dataDir(); err == nil {
			dirs = []string{dir}
		}
	} else {
		dirs, _ = hostDirs()
	}
	for _, dir := range dirs {
		data, err := os.ReadFile(filepath.Join(dir, HostName+".json"))
		if err != nil {
			continue
		}
		var manifest struct{ Path string }
		if json.Unmarshal(data, &manifest) == nil && manifest.Path != "" {
			return manifest.Path, true
		}
	}
	return "", false
}

// The browser can reuse an unpacked extension's ID and storage. Keep the
// credential in the verified installation and only its digest in host state.
func pair(dir, ext string) error {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return err
	}
	token := hex.EncodeToString(key[:])
	if err := privatefile.Write(filepath.Join(ext, pairingFile), token); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(token))
	return privatefile.Write(filepath.Join(dir, pairingHash), hex.EncodeToString(sum[:]))
}

func paired(token string) bool {
	if len(token) != 64 {
		return false
	}
	dir, err := dataDir()
	if err != nil {
		return false
	}
	want, err := os.ReadFile(filepath.Join(dir, pairingHash))
	sum := sha256.Sum256([]byte(token))
	return err == nil && subtle.ConstantTimeCompare(want, []byte(hex.EncodeToString(sum[:]))) == 1
}

func unpair(dir string) error {
	if err := privatefile.CheckDirectory(dir); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := os.Remove(filepath.Join(dir, pairingHash)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Install registers exe with Chrome, Edge and Chromium for the current user.
func Install(exe, workDir string) error {
	if err := checkInstallation(exe); err != nil {
		return fmt.Errorf("use a private folder containing kairos and its extension, then run kairos browser install again: %w", err)
	}
	dir, err := dataDir()
	if err != nil {
		return err
	}
	if err := privatefile.Dir(dir); err != nil {
		return err
	}
	// Check every destination before revoking a working registration.
	var dirs []string
	if runtime.GOOS != "windows" {
		dirs, err = hostDirs()
		if err != nil {
			return err
		}
		for _, d := range dirs {
			if err := privatefile.EnsureDirectory(d); err != nil {
				return err
			}
		}
	}
	if err := unpair(dir); err != nil {
		return err
	}
	settings := Settings{WorkDir: workDir}
	// After an update the same extension goes on. Another program comes with
	// another extension folder, which has to be added first.
	if before, ok := Connected(); ok && before == exe {
		if old, err := LoadSettings(); err == nil {
			settings.Extension = old.Extension
		}
	}
	if err := writeJSON(filepath.Join(dir, "settings.json"), settings); err != nil {
		return err
	}
	if err := pair(dir, filepath.Join(filepath.Dir(exe), "extension")); err != nil {
		return fmt.Errorf("could not pair the browser extension: %w", err)
	}
	var origins []string
	for _, id := range Extensions() {
		origins = append(origins, origin(id))
	}
	manifest := map[string]interface{}{
		"name":            HostName,
		"description":     "Kairos work hours",
		"path":            exe,
		"type":            "stdio",
		"allowed_origins": origins,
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
	if err := unpair(dir); err != nil {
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
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := privatefile.CheckDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	return privatefile.Write(path, string(data))
}
