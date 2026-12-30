package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kairos/internal/archive"
	"github.com/spf13/cobra"
)

var archiveCmd = &cobra.Command{
	Use:   "archive",
	Short: "Archive old months to markdown",
	Long: `Archive past months' data to markdown files in ./.kairos/history/
This keeps SQLite lean while preserving historical data.`,
}

var archiveAutoCmd = &cobra.Command{
	Use:   "auto",
	Short: "Auto-archive all past months",
	Long:  `Automatically archive all complete months before the current month.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		historyPath := filepath.Join(filepath.Dir(cfg.DatabasePath), "history")
		archiver := archive.New(db, historyPath, trackerService.WeeklyGoal())

		archived, err := archiver.AutoArchivePastMonths()
		if err != nil {
			return err
		}

		if len(archived) == 0 {
			fmt.Println("No months to archive (current month or already archived)")
			return nil
		}

		fmt.Printf("Archived %d month(s):\n", len(archived))
		for _, f := range archived {
			fmt.Printf("  - %s\n", terminalText(f))
		}
		return nil
	},
}

var archiveMonthCmd = &cobra.Command{
	Use:   "month <YYYY-MM>",
	Short: "Archive a specific month",
	Long: `Archive a specific month to markdown. Use format YYYY-MM (e.g., 2025-01).

With --clean, its sessions are then removed from the database. Kairos asks before
that, saves a copy
of all your hours first and tells you how to go back.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Parse YYYY-MM
		t, err := time.Parse("2006-01", args[0])
		if err != nil {
			return fmt.Errorf("invalid format, use YYYY-MM (e.g., 2025-01)")
		}

		clean, _ := cmd.Flags().GetBool("clean")
		historyPath := filepath.Join(filepath.Dir(cfg.DatabasePath), "history")
		archiver := archive.New(db, historyPath, trackerService.WeeklyGoal())

		if clean {
			next := time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, cfg.GetLocation())
			if next.After(cfg.Now()) {
				return fmt.Errorf("%s isn't over yet, so it can't be removed from the database", t.Format("January 2006"))
			}
			fmt.Printf("This saves %s as Markdown and then removes its sessions from the database.\n", t.Format("January 2006"))
			if !confirmed(cmd, "Remove them?") {
				return nil
			}
			return archiveAndClean(archiver, t, next)
		}
		if err := archiver.ArchiveMonth(t.Year(), t.Month(), false); err != nil {
			return err
		}
		fmt.Printf("Archived %s to %s\n", t.Format("January 2006"), terminalText(archivePath(historyPath, t)))
		return nil
	},
}

func archivePath(historyPath string, month time.Time) string {
	return filepath.Join(historyPath, month.Format("2006-01")+".md")
}

func archiveAndClean(archiver *archive.Archiver, month, next time.Time) error {
	// Worked out while the sessions are still there, because without them the
	// month would count as minus hours. Saved only once they are gone.
	carry, err := trackerService.CarriedBalance(next.AddDate(0, -1, 0), next)
	if err != nil {
		return err
	}
	copied, err := backups.Before("clean-"+month.Format("2006-01"), cfg.Now())
	if err != nil {
		return err
	}
	if err := archiver.ArchiveMonth(month.Year(), month.Month(), true); err != nil {
		os.Remove(copied) // nothing was removed
		return err
	}
	if err := carry(); err != nil {
		return fmt.Errorf("the overtime balance wasn't updated: %w. To go back: kairos backup restore \"%s\"", err, copied)
	}
	historyPath := filepath.Join(filepath.Dir(cfg.DatabasePath), "history")
	fmt.Printf("Archived %s to %s\n", month.Format("January 2006"), terminalText(archivePath(historyPath, month)))
	fmt.Println("Its sessions are no longer in the database. Leave stays, and the overtime balance is unchanged.")
	printUndo(copied)
	return nil
}

var archiveListCmd = &cobra.Command{
	Use:   "list",
	Short: "List archived months",
	RunE: func(cmd *cobra.Command, args []string) error {
		historyPath := filepath.Join(filepath.Dir(cfg.DatabasePath), "history")
		archiver := archive.New(db, historyPath, trackerService.WeeklyGoal())

		archives, err := archiver.ListArchives()
		if err != nil {
			return err
		}

		if len(archives) == 0 {
			fmt.Println("No archives found")
			return nil
		}

		fmt.Println("Archived months:")
		for _, a := range archives {
			fmt.Printf("  %s\n", terminalText(a))
		}
		return nil
	},
}

// Keep Markdown line breaks while treating a lone carriage return as data.
func printArchive(cmd *cobra.Command, markdown string) error {
	var out strings.Builder
	for line := range strings.SplitSeq(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n") {
		out.WriteString(terminalText(line))
		out.WriteByte('\n')
	}
	_, err := fmt.Fprint(cmd.OutOrStdout(), out.String())
	return err
}

var archiveShowCmd = &cobra.Command{
	Use:   "show <YYYY-MM>",
	Short: "Show archived month data",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		t, err := time.Parse("2006-01", args[0])
		if err != nil {
			return fmt.Errorf("invalid format, use YYYY-MM (e.g., 2025-01)")
		}

		historyPath := filepath.Join(filepath.Dir(cfg.DatabasePath), "history")
		archiver := archive.New(db, historyPath, trackerService.WeeklyGoal())

		content, err := archiver.ReadArchive(t.Year(), t.Month())
		if err != nil {
			return err
		}

		return printArchive(cmd, content)
	},
}

var historyCmd = &cobra.Command{
	Use:   "history [months]",
	Short: "Show historical summary",
	Long:  `Show summary of archived months. Optionally specify how many months back.`,
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		monthsBack := 3
		if len(args) > 0 {
			n, err := strconv.Atoi(args[0])
			if err != nil || n < 1 {
				return fmt.Errorf("%q is not a number of months", args[0])
			}
			monthsBack = n
		}

		historyPath := filepath.Join(filepath.Dir(cfg.DatabasePath), "history")
		archiver := archive.New(db, historyPath, trackerService.WeeklyGoal())

		context, err := archiver.GetHistoryContext(monthsBack)
		if err != nil {
			return err
		}

		if context == "" {
			fmt.Println("No historical data found. Run 'kairos archive auto' first.")
			return nil
		}

		return printArchive(cmd, context)
	},
}

func init() {
	archiveCmd.AddCommand(archiveAutoCmd)
	archiveCmd.AddCommand(archiveMonthCmd)
	archiveCmd.AddCommand(archiveListCmd)
	archiveCmd.AddCommand(archiveShowCmd)

	addConfirmFlags(archiveMonthCmd)
	archiveMonthCmd.Flags().Bool("clean", false, "Remove the archived sessions from the database (saves a copy first)")
}
