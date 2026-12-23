package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/kairos/internal/browser"
	"github.com/spf13/cobra"
)

var dashboardBrowser string

var dashboardCmd = &cobra.Command{
	Use:     "dashboard",
	Aliases: []string{"dash"},
	Short:   "Open the dashboard in your browser",
	Long: `Open the dashboard in Chrome or Edge. It is a page of the Kairos extension, so
there is no server to start or stop.`,
	Args: cobra.NoArgs,
	// Replaces the root setup: opening a page needs no hours.
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error { return nil },
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, err := browser.LoadSettings(); err != nil {
			return fmt.Errorf("connect the extension first with \"kairos browser install\"")
		}
		program, err := findBrowser(dashboardBrowser)
		if err != nil {
			return err
		}
		if err := exec.Command(program, browser.DashboardPage).Start(); err != nil {
			return fmt.Errorf("could not open the browser: %w", err)
		}
		fmt.Println("Opening the dashboard. If the page is blocked, add the Kairos extension to that browser first.")
		return nil
	},
}

// findBrowser returns the program of the browser with that name, or of the first
// one that is installed when the name is empty.
func findBrowser(name string) (string, error) {
	browsers := browserPrograms()
	for _, b := range browsers {
		if name != "" && !strings.EqualFold(name, b.name) {
			continue
		}
		for _, program := range b.programs {
			if path, err := exec.LookPath(program); err == nil {
				return path, nil
			}
		}
	}
	if name != "" {
		return "", fmt.Errorf("could not find %q; use chrome, edge or chromium", name)
	}
	return "", fmt.Errorf("could not find Chrome or Edge; open %s in your browser", browser.DashboardPage)
}

type browserProgram struct {
	name     string
	programs []string
}

func browserPrograms() []browserProgram {
	switch runtime.GOOS {
	case "windows":
		in := func(path string) (programs []string) {
			for _, root := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
				if dir := os.Getenv(root); dir != "" {
					programs = append(programs, filepath.Join(dir, path))
				}
			}
			return programs
		}
		return []browserProgram{
			{"chrome", in(`Google\Chrome\Application\chrome.exe`)},
			{"edge", in(`Microsoft\Edge\Application\msedge.exe`)},
			{"chromium", in(`Chromium\Application\chrome.exe`)},
		}
	case "darwin":
		return []browserProgram{
			{"chrome", []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"}},
			{"edge", []string{"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"}},
			{"chromium", []string{"/Applications/Chromium.app/Contents/MacOS/Chromium"}},
		}
	}
	return []browserProgram{
		{"chrome", []string{"google-chrome", "google-chrome-stable"}},
		{"edge", []string{"microsoft-edge", "microsoft-edge-stable"}},
		{"chromium", []string{"chromium", "chromium-browser"}},
	}
}

func init() {
	dashboardCmd.Flags().StringVar(&dashboardBrowser, "browser", "", "chrome, edge or chromium (default: the first one installed)")
	rootCmd.AddCommand(dashboardCmd)
}
