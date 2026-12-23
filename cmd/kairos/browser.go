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

Run "kairos browser install" once, and again if you move the kairos program.`,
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
		if err := browser.Uninstall(); err != nil {
			return err
		}
		fmt.Println("Browser connection removed. Your hours are unchanged.")
		return nil
	},
}

var browserHostCmd = &cobra.Command{
	Use:    "host",
	Short:  "Answer the browser extension (started by the browser)",
	Hidden: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		service, hostDB, setupErr := openForBrowser()
		if hostDB != nil {
			defer hostDB.Close()
		}
		return browser.Serve(os.Stdin, os.Stdout, func(req browser.Request) (browser.Response, error) {
			// Report setup problems in the popup, where the person can see them.
			if setupErr != nil {
				return browser.Response{}, setupErr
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
	if err := os.Chdir(settings.WorkDir); err != nil {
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
		return nil, hostDB, err
	}
	service := browser.NewService(hostDB, hours, conf.GetLocation(), config.SaveSchedule)
	service.SetBackups(backup.New(hostDB, conf.DatabasePath))
	service.SetTransfer(transfer.New(hostDB, conf.DatabasePath, conf.Settings(), config.SaveSettings))
	return service, hostDB, nil
}

func init() {
	// The browser starts the program with the extension's address as its first
	// argument and can't be told to pass a subcommand.
	if len(os.Args) > 1 && os.Args[1] == browser.Origin {
		os.Args = []string{os.Args[0], "browser", "host"}
	}
	browserCmd.AddCommand(browserInstallCmd, browserUninstallCmd, browserHostCmd)
	rootCmd.AddCommand(browserCmd)
}
