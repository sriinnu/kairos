package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/kairos/internal/browser"
	"github.com/kairos/internal/config"
	"github.com/spf13/cobra"
)

//go:embed start.html
var startPage string

// openCmd is what the installers and the Start menu run.
var openCmd = &cobra.Command{
	Use:               "open",
	Short:             "Open the dashboard, or the first steps if the extension isn't added yet",
	Args:              cobra.NoArgs,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error { return nil },
	RunE: func(cmd *cobra.Command, args []string) error {
		settings, err := browser.LoadSettings()
		if err != nil {
			return fmt.Errorf("connect the extension first with \"kairos browser install\"")
		}
		program, err := findBrowser("")
		if err != nil {
			return err
		}
		page := settings.DashboardPage()
		if settings.Extension == "" {
			if page, err = writeStartPage(); err != nil {
				return err
			}
		}
		return exec.Command(program, page).Start()
	},
}

type start struct {
	ChromeStore, EdgeStore string // addresses, empty until Kairos is in the store
	Folder                 string // of the extension
	Hours                  string
	Mac                    bool
}

// writeStartPage saves the first steps for this computer and returns their address.
func writeStartPage() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	conf, err := config.Load()
	if err != nil {
		return "", err
	}
	home, err := config.Home()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(home, 0755); err != nil {
		return "", err
	}
	path := filepath.Join(home, "start.html")
	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	err = renderStart(file, start{
		ChromeStore: storePage("https://chromewebstore.google.com/detail/", browser.ChromeStoreID),
		EdgeStore:   storePage("https://microsoftedge.microsoft.com/addons/detail/", browser.EdgeStoreID),
		Folder:      filepath.Join(filepath.Dir(exe), "extension"),
		Hours:       filepath.Dir(conf.DatabasePath),
		Mac:         runtime.GOOS == "darwin",
	})
	return fileURL(path), err
}

func storePage(store, id string) string {
	if id == "" {
		return ""
	}
	return store + id
}

func fileURL(path string) string {
	path = filepath.ToSlash(path)
	if path[0] != '/' {
		path = "/" + path // C:/...
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func renderStart(file *os.File, s start) error {
	page, err := template.New("start").Parse(startPage)
	if err != nil {
		return err
	}
	return page.Execute(file, s)
}

func init() { rootCmd.AddCommand(openCmd) }
