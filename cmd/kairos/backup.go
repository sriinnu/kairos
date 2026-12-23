package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kairos/internal/backup"
	"github.com/spf13/cobra"
)

var backupCmd = &cobra.Command{
	Use:   "backup",
	Short: "Save a copy of your hours now",
	Long: `Kairos saves a copy of your hours every day it is used, in the folder "backups"
next to them. It keeps the last 14 days and one copy for each of the last 12 months.

With --folder, every copy is also saved in a second folder, such as one that is
synced to another computer.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("folder") {
			folder, _ := cmd.Flags().GetString("folder")
			if err := backups.SetFolder(folder, trackerService.Now()); err != nil {
				return err
			}
		}
		if err := backups.Now(trackerService.Now()); err != nil {
			return err
		}
		return listBackups()
	},
}

var backupListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the copies",
	Args:  cobra.NoArgs,
	RunE:  func(cmd *cobra.Command, args []string) error { return listBackups() },
}

func listBackups() error {
	settings, err := backups.Settings()
	if err != nil {
		return err
	}
	for _, folder := range []string{backups.Dir, settings.Folder} {
		if folder == "" {
			continue
		}
		days, err := backup.List(folder)
		if err != nil {
			return err
		}
		fmt.Printf("%s\n", folder)
		if len(days) == 0 {
			fmt.Println("  No copies yet")
		}
		for _, day := range days {
			fmt.Printf("  %s\n", day)
		}
	}
	return nil
}

var backupRestoreCmd = &cobra.Command{
	Use:   "restore <YYYY-MM-DD or file>",
	Short: "Go back to a copy",
	Long: `Put a copy in place of your hours. What you have now is saved first, so you can
go back again.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		path := args[0]
		if _, err := time.Parse("2006-01-02", path); err == nil {
			path = filepath.Join(backups.Dir, "kairos-"+path+".db")
		}
		if _, err := os.Stat(path); err != nil {
			return err
		}
		fmt.Printf("This puts %s in place of your hours. What you have now is saved first.\n", path)
		if !confirmed(cmd, "Replace your hours?") {
			return nil
		}
		before, err := backups.Restore(path, cfg.DatabasePath, trackerService.Now())
		if err != nil {
			return err
		}
		fmt.Printf("Your hours are now those from %s.\nThe ones from before are in %s\n",
			strings.TrimSuffix(filepath.Base(path), ".db"), before)
		return nil
	},
}

// saveDailyBackup only warns, because a missing copy mustn't stop the work.
func saveDailyBackup() {
	if err := backups.Daily(cfg.Now()); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
	}
}

func init() {
	backupCmd.Flags().String("folder", "", "Folder for a second copy, or \"\" for none")
	addConfirmFlags(backupRestoreCmd)
	backupCmd.AddCommand(backupListCmd, backupRestoreCmd)
	rootCmd.AddCommand(backupCmd)
}
