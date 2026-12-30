package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kairos/internal/backup"
	"github.com/kairos/internal/browser"
	"github.com/kairos/internal/config"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/transfer"
	"github.com/spf13/cobra"
)

var browserCmd = &cobra.Command{
	Use:   "browser",
	Short: "Connect the Kairos browser extension",
	Long: `Connect the browser extension in the extension folder to this Kairos.

Run "kairos browser install" after installing, moving or updating Kairos.
Keep the installed folder private and reload the matching extension.`,
	// Replaces the root setup: these commands need neither the AI service nor
	// auto-archive, which prints to stdout and would break the browser connection.
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error { return nil },
}

var browserInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Let the browser extension use this Kairos",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if strings.Contains(filepath.ToSlash(exe), "/go-build") {
			return fmt.Errorf("build kairos first; \"go run\" uses a temporary program that the browser can't start later")
		}
		workDir, err := os.Getwd()
		if err != nil {
			return err
		}
		if config.Installed() {
			if workDir, err = installedHours(); err != nil {
				return err
			}
		}
		conf, err := config.Load()
		if err != nil {
			return err
		}
		if err := browser.Install(exe, workDir); err != nil {
			return err
		}
		fmt.Printf("Browser connection installed.\n  Program: %s\n  Hours:   %s\n", exe, conf.DatabasePath)
		return nil
	},
}

var browserUninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Disconnect the browser extension",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if exe, err := os.Executable(); err == nil && config.Installed() {
			// Another Kairos, such as one built from source, may have taken over.
			if connected, ok := browser.Connected(); ok && connected != exe {
				fmt.Printf("The browser uses the Kairos in %s, so its connection stays.\n", filepath.Dir(connected))
				return nil
			}
		}
		if err := browser.Uninstall(); err != nil {
			return err
		}
		fmt.Println("Browser connection removed. Your hours are unchanged.")
		return nil
	},
}

// callerID is the extension that started Kairos, if one did.
var callerID string

// installedHours finds the hours for a Kairos that an installer put here, makes
// their folder on the first start, and returns it. Hours that the browser shows
// until now are used where they are.
func installedHours() (string, error) {
	if connected, ok := browser.Connected(); ok && !config.IsInstalled(filepath.Dir(connected)) {
		settings, err := browser.LoadSettings()
		if err != nil {
			settings = &browser.Settings{}
		}
		if folder, ok := config.FindHours(filepath.Dir(connected), settings.WorkDir); ok {
			if err := config.UseHoursIn(folder); err != nil {
				return "", err
			}
		}
	}
	folder, err := config.HoursFolder()
	if err != nil {
		return "", err
	}
	return folder, os.MkdirAll(filepath.Join(folder, ".kairos"), 0700)
}

var browserHostCmd = &cobra.Command{
	Use:    "host",
	Short:  "Answer the browser extension (started by the browser)",
	Hidden: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		var service *browser.Service
		var hostDB *storage.Database
		defer func() {
			if hostDB != nil {
				hostDB.Close()
			}
		}()
		return browser.Serve(os.Stdin, os.Stdout, func(req browser.Request) (browser.Response, error) {
			if service == nil {
				var err error
				service, hostDB, err = openForBrowser()
				if err != nil {
					return browser.Response{}, err
				}
			}
			return service.Handle(req)
		})
	},
}

func openForBrowser() (*browser.Service, *storage.Database, error) {
	settings, err := browser.LoadSettings()
	if err != nil {
		return nil, nil, fmt.Errorf("run \"kairos browser install\" again: %w", err)
	}
	if err := settings.SawExtension(callerID); err != nil {
		return nil, nil, err
	}
	// An installed Kairos knows where the hours are, and says so if they are gone.
	if err := os.Chdir(settings.WorkDir); err != nil && !config.Installed() {
		return nil, nil, fmt.Errorf("run \"kairos browser install\" again: %w", err)
	}
	conf, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	hostDB, err := storage.New(conf.DatabasePath, conf.GetLocation())
	if err != nil {
		return nil, nil, err
	}
	hours := tracker.NewWithLocation(hostDB, conf.WeeklyGoal, conf.GetLocation())
	hours.SetLeaveTowardGoal(conf.LeaveTowardGoal)
	hours.SetSchedule(conf.Schedule())
	if err := hours.Load(conf.Now()); err != nil {
		hostDB.Close()
		return nil, nil, err
	}
	service := browser.NewService(hostDB, hours, conf.GetLocation(), config.SaveSchedule)
	service.SetBackups(backup.New(hostDB, conf.DatabasePath))
	service.SetTransfer(transfer.New(hostDB, conf.DatabasePath, conf.Settings(), config.SaveSettings))
	return service, hostDB, nil
}

func init() {
	// The browser starts the program with the extension's address as its first
	// argument and can't be told to pass a subcommand.
	if len(os.Args) > 1 {
		if id, ok := browser.CallerID(os.Args[1]); ok {
			callerID = id
			os.Args = []string{os.Args[0], "browser", "host"}
		}
	}
	browserCmd.AddCommand(browserInstallCmd, browserUninstallCmd, browserHostCmd)
	rootCmd.AddCommand(browserCmd)
}
