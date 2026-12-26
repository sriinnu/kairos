package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
	"github.com/spf13/cobra"
)

func newLeaveTypeCmd(use string, aliases []string, leaveType work.LeaveType) *cobra.Command {
	name := strings.ToLower(leaveType.Label())
	cmd := &cobra.Command{
		Use:     use + " [date]",
		Aliases: aliases,
		Short:   "Record " + name + " as full days or hours",
		Long: fmt.Sprintf(`Record %[1]s. Without a date it applies to today, and without --hours it is a full day.
Weekends in a range are skipped.

Dates can be YYYY-MM-DD, today, tomorrow or yesterday.

Examples:
  kairos %[2]s                                  # today, full day
  kairos %[2]s --hours 2.5                      # 2.5 hours today
  kairos %[2]s --time 09:00-10:30               # from 09:00 to 10:30 today
  kairos %[2]s 2027-02-01 --to 2027-02-05       # a whole week
  kairos %[2]s tomorrow --note "back Thursday"`, name, use),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return recordLeave(cmd, leaveType, args)
		},
	}
	addLeaveFlags(cmd)
	return cmd
}

func addLeaveFlags(cmd *cobra.Command) {
	cmd.Flags().String("to", "", "Last day of a range")
	cmd.Flags().Float64("hours", 0, "Hours per day instead of a full day")
	cmd.Flags().String("time", "", "Part of a day by the clock, such as 09:00-10:30")
	cmd.Flags().StringP("note", "n", "", "Add a note")
}

// recordLeave adds leave from the date in args, or today, with the flags of cmd.
func recordLeave(cmd *cobra.Command, leaveType work.LeaveType, args []string) error {
	start := trackerService.Now()
	var err error
	if len(args) > 0 {
		if start, err = parseLeaveDate(args[0]); err != nil {
			return err
		}
	}
	end := start
	if to, _ := cmd.Flags().GetString("to"); to != "" {
		if end, err = parseLeaveDate(to); err != nil {
			return err
		}
	}
	hours, _ := cmd.Flags().GetFloat64("hours")
	if cmd.Flags().Changed("hours") && hours == 0 {
		return fmt.Errorf("hours must be more than 0; leave out --hours for a full day")
	}
	note, _ := cmd.Flags().GetString("note")

	var entries []storage.LeaveEntry
	if span, _ := cmd.Flags().GetString("time"); span != "" {
		if cmd.Flags().Changed("to") {
			return fmt.Errorf("--time is for one day; leave out --to")
		}
		from, to, ok := strings.Cut(span, "-")
		if !ok {
			return fmt.Errorf("--time needs two times, such as 09:00-10:30")
		}
		entries, err = trackerService.AddTimedLeave(leaveType, start, strings.TrimSpace(from), strings.TrimSpace(to), hours, note)
	} else {
		entries, err = trackerService.AddLeave(leaveType, start, end, hours, note)
	}
	if err != nil {
		return err
	}

	total := 0.0
	for _, e := range entries {
		total += e.Hours()
	}
	first, last := entries[0], entries[len(entries)-1]
	when := first.Date.Format("Mon, Jan 2 2006")
	if len(entries) > 1 {
		when = fmt.Sprintf("%s - %s, %d work days", first.Date.Format("Mon, Jan 2 2006"), last.Date.Format("Mon, Jan 2 2006"), len(entries))
	}
	fmt.Printf("%s recorded: %s (%.2fh)\n", terminalText(leaveType.Label()), when, total)
	return printLeft(leaveType)
}

var leaveAddCmd = &cobra.Command{
	Use:   "add <account> [date]",
	Short: "Record leave of any kind, also one that you added",
	Example: `  kairos leave add "Casual leave"
  kairos leave add "Casual leave" tomorrow --hours 2`,
	Args: cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		leaveType, err := work.ParseLeaveType(args[0])
		if err != nil {
			return err
		}
		return recordLeave(cmd, leaveType, args[1:])
	},
}

var leaveCmd = &cobra.Command{
	Use:   "leave [year]",
	Short: "List vacation, time off and sick leave with yearly totals",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		now := trackerService.Now()
		year := now.Year()
		if len(args) > 0 {
			y, err := strconv.Atoi(args[0])
			if err != nil || y < 1000 || y > 9999 {
				return fmt.Errorf("invalid year: %s", args[0])
			}
			year = y
		}
		loc := cfg.GetLocation()
		entries, err := db.GetLeaveInRange(
			time.Date(year, 1, 1, 0, 0, 0, 0, loc), time.Date(year, 12, 31, 0, 0, 0, 0, loc))
		if err != nil {
			return err
		}

		fmt.Printf("Leave in %d\n", year)
		taken := make(map[work.LeaveType]float64)
		planned := make(map[work.LeaveType]float64)
		hours := make(map[work.LeaveType]float64)
		today := now.Format("2006-01-02")
		for _, e := range entries {
			fmt.Printf("  %s  %s  %s%s\n", shortID(e.ID), e.Date.Format("Mon 2006-01-02"), describeLeave(e), noteSuffix(e.Note))
			hours[e.Type] += e.Hours()
			if e.Date.Format("2006-01-02") > today {
				planned[e.Type] += trackerService.LeaveDays(e)
			} else {
				taken[e.Type] += trackerService.LeaveDays(e)
			}
		}
		if len(entries) == 0 {
			fmt.Println("  Nothing recorded")
		}
		fmt.Println()
		types := slices.Clone(work.LeaveTypes)
		for _, e := range entries {
			if !slices.Contains(types, e.Type) {
				types = append(types, e.Type)
			}
		}
		for _, t := range types {
			line := fmt.Sprintf("%-11s taken %s, planned %s days (%.2fh)", terminalText(t.Label())+":", formatDays(taken[t]), formatDays(planned[t]), hours[t])
			if t == work.LeaveVacation && cfg.VacationDays > 0 && trackerService.Account(t) == nil {
				line += fmt.Sprintf(" | %s of %s days left", formatDays(cfg.VacationDays-taken[t]-planned[t]), formatDays(cfg.VacationDays))
			}
			fmt.Println(line)
		}
		if year != now.Year() || len(trackerService.Accounts()) == 0 {
			return nil
		}
		fmt.Println()
		return printAccounts(false)
	},
}

var leaveDeleteCmd = &cobra.Command{
	Use:     "delete <id>",
	Aliases: []string{"del", "rm", "remove"},
	Short:   "Delete one leave entry (IDs are shown by 'kairos leave')",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		entry, err := db.GetLeaveByID(args[0])
		if err != nil {
			return err
		}
		what := fmt.Sprintf("%s, %s%s", entry.Date.Format("Mon 2006-01-02"), describeLeave(*entry), noteSuffix(entry.Note))
		fmt.Printf("This deletes %s\n", what)
		if !confirmed(cmd, "Delete it?") {
			return nil
		}
		if err := deleting(func() error { return db.DeleteLeave(entry.ID) }); err != nil {
			return err
		}
		fmt.Printf("Deleted: %s\n", what)
		printUndoDelete()
		return nil
	},
}

func parseLeaveDate(s string) (time.Time, error) {
	now := trackerService.Now()
	switch strings.ToLower(s) {
	case "today":
		return now, nil
	case "tomorrow":
		return now.AddDate(0, 0, 1), nil
	case "yesterday":
		return now.AddDate(0, 0, -1), nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, cfg.GetLocation())
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid date: %s (use YYYY-MM-DD, today, tomorrow or yesterday)", s)
	}
	return t, nil
}

func describeLeave(e storage.LeaveEntry) string {
	if e.Timed() {
		return fmt.Sprintf("%s %s - %s, %.2fh", terminalText(e.Type.Label()), terminalText(e.Start), terminalText(e.End), e.Hours())
	}
	if e.FullDay {
		return fmt.Sprintf("%s, full day (%.2fh)", terminalText(e.Type.Label()), e.Hours())
	}
	if e.Minutes < e.Booked {
		return fmt.Sprintf("%s, %.2fh of %.2fh, the rest was worked", terminalText(e.Type.Label()), e.Hours(), float64(e.Booked)/60)
	}
	return fmt.Sprintf("%s, %.2fh", terminalText(e.Type.Label()), e.Hours())
}

// leaveSuffix describes a day's leave for the end of a status line.
func leaveSuffix(entries []storage.LeaveEntry) string {
	s := ""
	for _, e := range entries {
		s += " | " + describeLeave(e)
	}
	return s
}

func noteSuffix(note string) string {
	if note == "" {
		return ""
	}
	return " - " + terminalText(note)
}

func formatDays(days float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", days), "0"), ".")
}

func init() {
	rootCmd.AddCommand(newLeaveTypeCmd("vacation", []string{"vac"}, work.LeaveVacation))
	rootCmd.AddCommand(newLeaveTypeCmd("sick", nil, work.LeaveSick))
	rootCmd.AddCommand(newLeaveTypeCmd("timeoff", []string{"time-off"}, work.LeaveTimeOff))
	addLeaveFlags(leaveAddCmd)
	addConfirmFlags(leaveDeleteCmd)
	leaveCmd.AddCommand(leaveAddCmd, leaveDeleteCmd)
	rootCmd.AddCommand(leaveCmd)
}
