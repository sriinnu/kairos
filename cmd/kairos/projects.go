package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/kairos/internal/report"
	"github.com/kairos/internal/tracker"
	"github.com/spf13/cobra"
)

var switchCmd = &cobra.Command{
	Use:   "switch <project>",
	Short: "Go on with another project",
	Long: `End the current session and start one for another project or client at the
same moment. Lunch is still taken off only once.`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		session, err := trackerService.GetActiveSession()
		if err != nil {
			return err
		}
		if session == nil {
			return fmt.Errorf("no active session found. Use: kairos clockin --project %q", strings.Join(args, " "))
		}
		if err := trackerService.SwitchProject(session, strings.Join(args, " "), trackerService.Now().Truncate(time.Second), tracker.AutoBreak); err != nil {
			return err
		}
		if session, err = trackerService.GetActiveSession(); err != nil {
			return err
		}
		fmt.Printf("Working on %s since %s\n", terminalText(session.Project), session.StartTime.Format("15:04"))
		return nil
	},
}

var projectsCmd = &cobra.Command{
	Use:   "projects [YYYY-MM]",
	Short: "Hours by project or client in a month",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		now := trackerService.Now()
		month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		if len(args) > 0 {
			var err error
			if month, err = time.ParseInLocation("2006-01", args[0], now.Location()); err != nil {
				return fmt.Errorf("invalid month, use YYYY-MM (e.g., 2026-01)")
			}
		}
		r, err := report.Build(db, month, month.AddDate(0, 1, -1))
		if err != nil {
			return err
		}
		projects := r.ByProject()
		if len(projects) == 0 {
			fmt.Printf("No projects in %s. Use: kairos clockin --project NAME\n", month.Format("January 2006"))
			return nil
		}
		fmt.Println(month.Format("January 2006"))
		for _, p := range projects {
			fmt.Printf("  %7s  %s\n", report.Hours(p.Worked), terminalText(p.Label))
		}
		return nil
	},
}

// setProject saves the --project flag, if it was given.
func setProject(cmd *cobra.Command, sessionID string) error {
	if !cmd.Flags().Changed("project") {
		return nil
	}
	name, _ := cmd.Flags().GetString("project")
	name, err := trackerService.ProjectName(name)
	if err != nil {
		return err
	}
	session, err := db.GetSessionByID(sessionID)
	if err != nil {
		return err
	}
	return db.SetProject(session.ID, name)
}

func init() {
	clockinCmd.Flags().StringP("project", "p", "", "Project or client")
	editCmd.Flags().StringP("project", "p", "", "Project or client, or \"\" for none")
	rootCmd.AddCommand(switchCmd, projectsCmd)
}
