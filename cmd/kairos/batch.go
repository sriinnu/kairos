package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/spf13/cobra"
)

var batchCmd = &cobra.Command{
	Use:     "batch",
	Aliases: []string{"bulk", "batchedit"},
	Short:   "Edit or delete several sessions at once",
	Long: `Edit or delete several sessions at once. Choose them by ID or by day.

Examples:
  kairos batch edit --ids a1b2c3d4,e5f6a7b8 --note "Team meeting"
  kairos batch edit --date 2027-01-15 --project "Client A" --dry-run
  kairos batch delete --date 2027-01-15

"batch delete" shows what it deletes and asks first. Both save a
copy of all your hours before they change anything.`,
}

var batchEditCmd = &cobra.Command{
	Use:   "edit",
	Short: "Give several sessions the same note, break or project",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		flags := cmd.Flags()
		setNote, setBreak, setProject := flags.Changed("note"), flags.Changed("break"), flags.Changed("project")
		if !setNote && !setBreak && !setProject {
			return fmt.Errorf("say what to change with --note, --break or --project")
		}
		note, _ := flags.GetString("note")
		breakMinutes, _ := flags.GetInt("break")
		project, _ := flags.GetString("project")
		project, err := trackerService.ProjectName(project)
		if err != nil {
			return err
		}
		sessions, err := chosenSessions(cmd)
		if err != nil {
			return err
		}
		// Everything is checked first, so that nothing is left half done.
		for i := range sessions {
			s := &sessions[i]
			if setBreak {
				if err := checkBreak(*s, breakMinutes); err != nil {
					return err
				}
				s.BreakMinutes = breakMinutes
			}
			if setNote {
				s.Note = note
			}
			if setProject {
				s.Project = project
			}
		}
		if dryRun, _ := flags.GetBool("dry-run"); dryRun {
			fmt.Printf("This would change %s to:\n", countSessions(sessions))
			printSessions(sessions)
			fmt.Println("Nothing was changed.")
			return nil
		}

		copied, err := backups.Before("batch-edit", cfg.Now())
		if err != nil {
			return err
		}
		if err := db.UpdateSessions(sessions); err != nil {
			return err
		}
		fmt.Printf("Changed %s to:\n", countSessions(sessions))
		printSessions(sessions)
		printUndo(copied)
		return nil
	},
}

var batchDeleteCmd = &cobra.Command{
	Use:   "delete",
	Short: "Delete several sessions",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		sessions, err := chosenSessions(cmd)
		if err != nil {
			return err
		}
		ids := make([]string, len(sessions))
		for i, s := range sessions {
			if s.EndTime == nil {
				return fmt.Errorf("the session %s is still running, so nothing was deleted. Clock out first", shortID(s.ID))
			}
			ids[i] = s.ID
		}
		fmt.Printf("This deletes %s:\n", countSessions(sessions))
		printSessions(sessions)
		if dryRun, _ := cmd.Flags().GetBool("dry-run"); dryRun {
			fmt.Println("Nothing was deleted.")
			return nil
		}
		if !confirmed(cmd, "Delete all of them?") {
			return nil
		}

		copied, err := backups.Before("batch-delete", cfg.Now())
		if err != nil {
			return err
		}
		if err := deleting(func() error { return db.DeleteSessions(ids) }); err != nil {
			return err
		}
		fmt.Printf("Deleted %s. A copy from before is in %s\n", countSessions(sessions), copied)
		printUndoDelete()
		return nil
	},
}

// chosenSessions finds the sessions for --ids or --date.
func chosenSessions(cmd *cobra.Command) ([]storage.WorkSession, error) {
	ids, _ := cmd.Flags().GetStringSlice("ids")
	date, _ := cmd.Flags().GetString("date")
	if (len(ids) == 0) == (date == "") {
		return nil, fmt.Errorf("choose sessions with either --ids or --date")
	}

	var sessions []storage.WorkSession
	if date == "" {
		seen := make(map[string]bool)
		for _, id := range ids {
			session, err := db.GetSessionByID(strings.TrimSpace(id))
			if err != nil {
				return nil, err
			}
			if !seen[session.ID] {
				seen[session.ID] = true
				sessions = append(sessions, *session)
			}
		}
		return sessions, nil
	}

	day, err := time.ParseInLocation("2006-01-02", date, cfg.GetLocation())
	if err != nil {
		return nil, fmt.Errorf("%q is not a date like 2027-01-15", date)
	}
	found, err := db.GetSessionsInRange(day, day)
	if err != nil {
		return nil, err
	}
	for _, s := range found {
		if s.StartTime.Format("2006-01-02") == date { // not a night shift from the day before
			sessions = append(sessions, s)
		}
	}
	if len(sessions) == 0 {
		return nil, fmt.Errorf("no session started on %s", date)
	}
	return sessions, nil
}

func checkBreak(s storage.WorkSession, minutes int) error {
	if s.EndTime == nil {
		return fmt.Errorf("the session %s is still running; its break is set when you clock out", shortID(s.ID))
	}
	if minutes < 0 || time.Duration(minutes)*time.Minute > s.EndTime.Sub(s.StartTime) {
		return fmt.Errorf("a break of %d minutes doesn't fit into the session %s", minutes, shortID(s.ID))
	}
	return nil
}

func countSessions(sessions []storage.WorkSession) string {
	if len(sessions) == 1 {
		return "1 session"
	}
	return fmt.Sprintf("%d sessions", len(sessions))
}

func printSessions(sessions []storage.WorkSession) {
	for _, s := range sessions {
		fmt.Printf("  %s\n", describeSession(s))
	}
}

func printUndo(copied string) {
	fmt.Printf("To undo this: kairos backup restore \"%s\"\n", copied)
}

func init() {
	for _, cmd := range []*cobra.Command{batchEditCmd, batchDeleteCmd} {
		cmd.Flags().StringSlice("ids", nil, "Session IDs, separated by commas")
		cmd.Flags().String("date", "", "All sessions that started on this day (YYYY-MM-DD)")
		cmd.Flags().Bool("dry-run", false, "Only show what would change")
	}
	batchEditCmd.Flags().StringP("note", "n", "", "Note to set")
	batchEditCmd.Flags().IntP("break", "b", 0, "Whole break to take off, in minutes")
	batchEditCmd.Flags().StringP("project", "p", "", "Project or client, or \"\" for none")
	addConfirmFlags(batchDeleteCmd)
	batchCmd.AddCommand(batchEditCmd, batchDeleteCmd)
}
