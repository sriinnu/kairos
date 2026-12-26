package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/kairos/internal/ai"
	"github.com/kairos/internal/config"
	"github.com/kairos/internal/privatefile"
	"github.com/kairos/internal/report"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
	"github.com/spf13/cobra"
)

var clockinCmd = &cobra.Command{
	Use:     "clockin [note]",
	Aliases: []string{"in", "ci"},
	Short:   "Start a work session",
	Long:    `Clock in to start tracking your work hours. Optionally add a note or override time with -t.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Checked before an earlier session is closed below
		timeStr, err := timeFlag(cmd, "time")
		if err != nil {
			return err
		}
		active, err := trackerService.GetActiveSession()
		if err != nil {
			return err
		}
		if active != nil {
			reader := bufio.NewReader(os.Stdin)
			fmt.Printf("Active session started at %s on %s.\n",
				active.StartTime.Format("15:04"), active.StartTime.Format("2006-01-02"))
			for {
				fmt.Print("Forgot to clock out? Enter clockout time (HH:MM), or press Enter to cancel: ")
				line, err := reader.ReadString('\n')
				if err != nil && err != io.EOF {
					return err
				}
				timeStr := strings.TrimSpace(line)
				if timeStr == "" {
					return fmt.Errorf("clockin cancelled; active session is still open")
				}
				if !isValidTimeInput(timeStr) {
					if err == io.EOF {
						return fmt.Errorf("invalid time format: %s", timeStr)
					}
					fmt.Println("Invalid time format. Use HH:MM (for example, 18:30).")
					continue
				}

				updated, err := trackerService.ClockOutWithTime(active.ID, tracker.AutoBreak, "", timeStr)
				if err != nil {
					return err
				}
				fmt.Printf("Closed previous session at %s | Break: %dmin\n",
					updated.EndTime.Format("15:04"), updated.BreakMinutes)
				break
			}
		}

		// Join all args as note (don't skip colons - notes can contain them)
		note := strings.Join(args, " ")

		session, err := trackerService.ClockInWithTime(note, timeStr)
		if err != nil {
			return err
		}
		if err := setProject(cmd, session.ID); err != nil {
			return err
		}

		fmt.Printf("Clocked in at %s\n", session.StartTime.Format("15:04"))
		if note != "" {
			fmt.Printf("Note: %s\n", terminalText(note))
		}
		return nil
	},
}

var clockoutCmd = &cobra.Command{
	Use:     "clockout [break-minutes]",
	Aliases: []string{"out", "co"},
	Short:   "End current work session",
	Long: `Clock out to end your current work session.
The lunch from your settings is taken off from 12:00 on, so not if you leave earlier
(30 min Mon-Thu, 0 on Friday unless you changed it). Breaks taken in the browser
extension come on top. Override lunch with an argument or the -b flag.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		session, err := trackerService.GetActiveSession()
		if err != nil {
			return err
		}
		if session == nil {
			return fmt.Errorf("no active session found")
		}

		// The lunch from the settings, unless the day already had it
		breakMinutes := tracker.AutoBreak

		// Override from flag first
		if cmd.Flags().Changed("break") {
			breakMinutes, _ = cmd.Flags().GetInt("break")
		} else if len(args) > 0 {
			// Or from positional argument
			parsed, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid break minutes: %s", args[0])
			}
			breakMinutes = parsed
		}
		if breakMinutes < 0 && breakMinutes != tracker.AutoBreak {
			return fmt.Errorf("invalid break minutes: %d", breakMinutes)
		}

		// Handle time override
		timeStr, err := timeFlag(cmd, "time")
		if err != nil {
			return err
		}
		updated, err := trackerService.ClockOutWithTime(session.ID, breakMinutes, "", timeStr)
		if err != nil {
			return err
		}

		duration := updated.EndTime.Sub(updated.StartTime)
		hours := duration.Hours() - float64(updated.BreakMinutes)/60.0
		fmt.Printf("Clocked out: %s | Duration: %.2fh | Break: %dmin\n", updated.EndTime.Format("15:04"), hours, updated.BreakMinutes)
		return nil
	},
}

var statusCmd = &cobra.Command{
	Use:     "status",
	Aliases: []string{"st", "today"},
	Short:   "Show today's progress",
	Long:    `Display your work hours progress for today.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		progress, err := trackerService.GetTodayProgress()
		if err != nil {
			return err
		}

		active, err := trackerService.GetActiveSession()
		if err != nil {
			return err
		}

		if active != nil {
			elapsed := time.Since(active.StartTime)
			h := int(elapsed.Hours())
			m := int(elapsed.Minutes()) % 60
			fmt.Printf("Today: %s | Hours worked: %.2f | Status: Currently working | Clocked in: %s (%dh %dm elapsed)%s\n",
				progress.Date.Format("Monday, Jan 2"), progress.TotalHours, active.StartTime.Format("15:04"), h, m, leaveSuffix(progress.Leave))
		} else {
			fmt.Printf("Today: %s | Hours worked: %.2f | Status: Not clocked in%s\n",
				progress.Date.Format("Monday, Jan 2"), progress.TotalHours, leaveSuffix(progress.Leave))
		}

		return nil
	},
}

var weekCmd = &cobra.Command{
	Use:     "week [last|date]",
	Aliases: []string{"w"},
	Short:   "Show weekly summary",
	Long:    `Display your work hours summary for the current week. Use "last" for previous week or a date (YYYY-MM-DD) for that week's summary.`,
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var progress *tracker.WeekProgress
		var err error

		if len(args) == 0 {
			progress, err = trackerService.GetWeeklyProgress()
		} else if args[0] == "last" {
			progress, err = trackerService.GetLastWeekProgress()
		} else {
			loc := cfg.GetLocation()
			// Try parsing as date
			t, parseErr := time.ParseInLocation("2006-01-02", args[0], loc)
			if parseErr != nil {
				// Try YYYY-MM-DD format variations
				for _, fmt := range []string{"2006-01-02", "Jan 2", "Jan 02", "1/2"} {
					if t, parseErr = time.ParseInLocation(fmt, args[0], loc); parseErr == nil {
						break
					}
				}
				if parseErr != nil {
					return fmt.Errorf("invalid date format: %s (use YYYY-MM-DD)", args[0])
				}
				if t.Year() == 0 { // the date was given without a year
					t = time.Date(cfg.Now().Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
				}
			}
			progress, err = trackerService.GetWeekProgressForDate(t)
		}

		if err != nil {
			return err
		}

		// Summary row
		var summary string
		if math.Abs(progress.RemainingHours) < 0.005 {
			summary = "Goal reached"
		} else if progress.RemainingHours > 0 {
			summary = fmt.Sprintf("Remaining: %.2fh", progress.RemainingHours)
		} else {
			summary = fmt.Sprintf("Overtime: +%.2fh", -progress.RemainingHours)
		}
		if progress.LeaveHours > 0 {
			leave := fmt.Sprintf("Leave: %.2fh", progress.LeaveHours)
			if progress.CreditedLeaveHours != progress.LeaveHours {
				leave += fmt.Sprintf(" (%.2fh counted)", progress.CreditedLeaveHours)
			}
			summary = leave + " | " + summary
		}
		fmt.Printf("Week: %s - %s | Total: %.2f/%gh | %s\n",
			progress.WeekStart.Format("Jan 2"), progress.WeekEnd.Format("Jan 2"),
			progress.TotalHours, progress.GoalHours, summary)

		if balance, err := trackerService.Balance(cfg.Now()); err != nil {
			return err
		} else if len(balance.Days) > 0 || balance.Opening != 0 {
			fmt.Printf("Overtime balance: %+.2fh (from %s to yesterday)\n", balance.Total.Hours(), balance.Since.Format("2 Jan 2006"))
		}

		// One row per day
		dayNames := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
		for i := 0; i < 7; i++ {
			dayDate := progress.WeekStart.AddDate(0, 0, i)
			dayKey := dayDate.Format("2006-01-02")
			hours := progress.DaysWorked[dayKey]
			dayName := dayNames[i]
			// Highlight today
			if i == 6 { // Sunday
				dayName = "Sun"
			}
			if dayDate.Format("2006-01-02") == cfg.Now().Format("2006-01-02") {
				fmt.Printf("  %s %s: %.2fh%s *\n", dayDate.Format("01/02"), dayName, hours, dayOffSuffix(progress, dayDate))
			} else {
				fmt.Printf("  %s %s: %.2fh%s\n", dayDate.Format("01/02"), dayName, hours, dayOffSuffix(progress, dayDate))
			}
		}

		return nil
	},
}

var monthCmd = &cobra.Command{
	Use:     "month",
	Aliases: []string{"m"},
	Short:   "Show monthly summary",
	Long:    `Display your work hours summary for the current month.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		progress, err := trackerService.GetMonthlyProgress()
		if err != nil {
			return err
		}

		fmt.Printf("Month: %s | Total hours: %.2f | Weeks tracked: %d | Daily avg: %.2f hrs\n",
			progress.Month.Format("January 2006"), progress.TotalHours, progress.WeekCount, progress.DailyAverage)
		if progress.LeaveHours > 0 {
			fmt.Printf("Leave this month: %.2fh\n", progress.LeaveHours)
		}

		return nil
	},
}

var editCmd = &cobra.Command{
	Use:     "edit [id]",
	Aliases: []string{"e", "update"},
	Short:   "Edit the current or last session",
	Long:    `Edit the current session, or a specific session by ID. Use without ID to edit today's session.`,
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		breakMinutes, _ := cmd.Flags().GetInt("break")
		note, _ := cmd.Flags().GetString("note")
		timeStr, err := timeFlag(cmd, "time")
		if err != nil {
			return err
		}
		endTimeStr, err := timeFlag(cmd, "end")
		if err != nil {
			return err
		}

		id := ""
		if len(args) == 0 {
			progress, err := trackerService.GetTodayProgress()
			if err != nil {
				return err
			}
			if progress.CurrentSessionID == "" {
				return fmt.Errorf("no active session. Use: kairos edit <id>")
			}
			id = progress.CurrentSessionID
		} else {
			id = args[0]
		}

		// Only update fields that were explicitly set
		breakChanged := cmd.Flags().Changed("break")
		noteChanged := cmd.Flags().Changed("note")

		session, err := db.GetSessionByID(id)
		if err != nil {
			return err
		}
		id = session.ID
		err = trackerService.EditSessionSelective(id, breakMinutes, breakChanged, note, noteChanged, timeStr, endTimeStr)
		if err != nil {
			return err
		}
		if err := setProject(cmd, id); err != nil {
			return err
		}

		fmt.Printf("Session %s updated\n", shortID(id))
		return nil
	},
}

var deleteCmd = &cobra.Command{
	Use:     "delete <id>",
	Aliases: []string{"del", "rm", "remove"},
	Short:   "Delete a session",
	Long:    `Delete a work session by its ID. Use 'sessions' to see IDs.`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		session, err := db.GetSessionByID(args[0])
		if err != nil {
			return err
		}
		fmt.Printf("This deletes %s\n", describeSession(*session))
		if !confirmed(cmd, "Delete it?") {
			return nil
		}
		if err := deleting(func() error { return db.DeleteSession(session.ID) }); err != nil {
			return err
		}
		fmt.Printf("Deleted %s\n", describeSession(*session))
		printUndoDelete()
		return nil
	},
}

// shortID is the part of an ID that is shown, and enough to find it again.
func shortID(id string) string { return terminalText(id[:min(8, len(id))]) }

// Keep each saved field on one terminal line without changing the stored text.
func terminalText(text string) string {
	var out strings.Builder
	for _, r := range text {
		if work.IsDisplayControl(r) {
			quoted := strconv.QuoteRuneToASCII(r)
			out.WriteString(quoted[1 : len(quoted)-1])
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func describeSession(s storage.WorkSession) string {
	text := fmt.Sprintf("%s  %s", shortID(s.ID), s.StartTime.Format("Mon 2 Jan 2006 15:04"))
	if s.EndTime == nil {
		text += " (still running)"
	} else {
		hours := s.EndTime.Sub(s.StartTime).Hours() - float64(s.BreakMinutes)/60
		text += fmt.Sprintf("-%s  %.2fh, %dmin break", s.EndTime.Format("15:04"), hours, s.BreakMinutes)
	}
	if label := terminalText(s.Label()); label != "" {
		text += "  " + label
	}
	return text
}

var sessionsCmd = &cobra.Command{
	Use:     "sessions",
	Aliases: []string{"ls", "list"},
	Short:   "List recent sessions",
	Long:    `Show your recent work sessions with IDs for editing.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		progress, err := trackerService.GetWeeklyProgress()
		if err != nil {
			return err
		}

		if len(progress.Sessions) == 0 {
			fmt.Println("No sessions this week")
			return nil
		}

		var lines []string
		for _, s := range progress.Sessions {
			duration := "active"
			if s.EndTime != nil {
				d := s.EndTime.Sub(s.StartTime).Hours() - float64(s.BreakMinutes)/60.0
				duration = fmt.Sprintf("%.1fh", d)
			}
			note := ""
			if label := terminalText(s.Label()); label != "" {
				note = " - " + label
			}
			status := ""
			if s.EndTime == nil {
				status = " [ACTIVE]"
			}
			lines = append(lines, fmt.Sprintf("%s %s %s (%s)%s%s", shortID(s.ID), s.Date.Format("Jan 02"), s.StartTime.Format("15:04"), duration, note, status))
		}
		fmt.Printf("Sessions: %s\n", strings.Join(lines, " | "))
		return nil
	},
}

func printAIResponse(cmd *cobra.Command, text string) error {
	_, err := fmt.Fprintln(cmd.OutOrStdout(), terminalText(text))
	return err
}

var askCmd = &cobra.Command{
	Use:     "ask \"your question\"",
	Aliases: []string{"a", "ai"},
	Short:   "Ask AI about your work hours",
	Long:    `Ask an AI-powered question about your work hours. Choose the provider with: kairos setup --provider ollama|openai|claude|gemini`,
	Args:    cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := aiService.Connect(cmd.Context())
		if err != nil {
			return err
		}

		question := strings.Join(args, " ")

		// Build work context
		ctx, err := ai.BuildWorkContext(trackerService)
		if err != nil {
			return err
		}

		answer, err := provider.Ask(cmd.Context(), question, ctx)
		if err != nil {
			return err
		}

		return printAIResponse(cmd, answer)
	},
}

var predictCmd = &cobra.Command{
	Use:   "predict",
	Short: "AI prediction for goal completion",
	Long:  `Get AI-powered predictions about when you'll reach your weekly goal.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := aiService.Connect(cmd.Context())
		if err != nil {
			return err
		}

		weekProgress, err := trackerService.GetWeeklyProgress()
		if err != nil {
			return err
		}

		prediction, err := provider.Predict(cmd.Context(), weekProgress)
		if err != nil {
			return err
		}

		return printAIResponse(cmd, prediction)
	},
}

var analyzeCmd = &cobra.Command{
	Use:   "analyze",
	Short: "AI analysis of work patterns",
	Long:  `Get AI-powered analysis of your work patterns and suggestions.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := aiService.Connect(cmd.Context())
		if err != nil {
			return err
		}

		analysis, err := provider.Analyze(cmd.Context(), dataQuerier)
		if err != nil {
			return err
		}

		return printAIResponse(cmd, analysis)
	},
}

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Show current configuration",
	Long:  `Display the current configuration settings and work rules.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		address := cfg.OllamaURL
		if config.CheckOllamaURL(address) != nil {
			address = "(invalid address)"
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Config: DB=%s | Ollama=%s (%s)\n", terminalText(cfg.DatabasePath), terminalText(address), terminalText(cfg.OllamaModel))
		fmt.Fprintln(cmd.OutOrStdout(), aiConnectionSummary(cfg))
		fmt.Printf("Rules: Weekly: %.2fh | %s\n", cfg.WeeklyGoal, cfg.Schedule())
		if from := trackerService.PlanFrom(); from.After(cfg.Now()) {
			fmt.Printf("       These hours start on %s\n", from.Format("2 Jan 2006"))
		}
		fmt.Printf("Leave: Counts toward weekly goal: %v | Vacation days per year: %s\n", terminalText(fmt.Sprint(cfg.LeaveTowardGoal)), formatDays(cfg.VacationDays))
		return nil
	},
}

func aiConnectionSummary(c *config.Config) string {
	provider := c.AIProvider
	switch provider {
	case config.ProviderOllama, config.ProviderOpenAI, config.ProviderClaude, config.ProviderGemini:
	default:
		provider = "unknown"
	}
	return fmt.Sprintf("AI: %s | %s", provider, c.APIKeyStatus())
}

var completionCmd = &cobra.Command{
	Use:   "completion [bash|zsh|fish|powershell]",
	Short: "Generate shell completion script",
	Long: `Generate shell completion script for kairos.

To load completions:

Bash:
  $ source <(kairos completion bash)

  # To load completions for each session, execute once:
  # Linux:
  $ kairos completion bash > /etc/bash_completion.d/kairos
  # macOS:
  $ kairos completion bash > /usr/local/etc/bash_completion.d/kairos

Zsh:
  # If shell completion is not already enabled in your environment,
  # you will need to enable it.  You can execute the following once:
  $ echo "autoload -U compinit; compinit" >> ~/.zshrc

  # To load completions for each session, execute once:
  $ kairos completion zsh > "${fpath[1]}/_kairos"

  # You will need to start a new shell for this setup to take effect.

Fish:
  $ kairos completion fish > ~/.config/fish/completions/kairos.fish

PowerShell:
  PS> kairos completion powershell > kairos.ps1
  # To load completions for every new session, run:
  PS> . kairos.ps1
`,
	DisableFlagsInUseLine: true,
	ValidArgs:             []string{"bash", "zsh", "fish", "powershell"},
	Args:                  cobra.ExactValidArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		switch args[0] {
		case "bash":
			return cmd.Root().GenBashCompletion(os.Stdout)
		case "zsh":
			return cmd.Root().GenZshCompletion(os.Stdout)
		case "fish":
			return cmd.Root().GenFishCompletion(os.Stdout, true)
		case "powershell":
			return cmd.Root().GenPowerShellCompletion(os.Stdout)
		}
		return nil
	},
}

var exportCmd = &cobra.Command{
	Use:     "export [format]",
	Aliases: []string{"exp"},
	Short:   "Export sessions to Markdown, CSV, JSON, or HTML",
	Long: `Export your work sessions to various formats.

Markdown has the total first, then months, weeks and days, with leave kept
apart from worked hours.

Examples:
  kairos export md -s 2026-12-01 -e 2026-12-31 -o december.md
  kairos export csv -o hours.csv
  kairos export json -s 2024-01-01 -e 2024-01-31
  kairos export html -o report.html`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, _ := cmd.Flags().GetString("format")
		outputPath, _ := cmd.Flags().GetString("output")

		if len(args) > 0 {
			format = args[0]
		}

		// Parse dates
		now := cfg.Now()
		startDate := now.AddDate(0, 0, -30)
		endDate := now
		if err := dayFlags(cmd, &startDate, &endDate); err != nil {
			return err
		}

		sessions, err := db.GetSessionsInRange(startDate, endDate)
		if err != nil {
			return err
		}

		leave, err := db.GetLeaveInRange(startDate, endDate)
		if err != nil {
			return err
		}

		write := func(output io.Writer) error {
			switch format {
			case "md", "markdown":
				r, err := report.Build(db, startDate, endDate)
				if err != nil {
					return err
				}
				_, err = io.WriteString(output, r.Markdown())
				return err
			case "csv":
				return exportCSV(output, sessions, leave)
			case "json":
				return exportJSON(output, sessions, leave)
			case "html":
				return exportHTML(output, sessions, leave, startDate, endDate)
			default:
				return fmt.Errorf("unknown format: %s (use md, csv, json, or html)", format)
			}
		}
		if outputPath == "" {
			return write(os.Stdout)
		}
		return privatefile.WriteReport(outputPath, write)
	},
}

var rangeCmd = &cobra.Command{
	Use:     "range [start|date]",
	Short:   "Show hours for a date range",
	Aliases: []string{"report", "between"},
	Long: `Show work hours for a custom date range.

Examples:
  kairos range                          # Last 7 days
  kairos range --start 2024-01-01 --end 2024-01-31  # January 2024
  kairos range last-month`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {

		now := cfg.Now()
		startDate := now.AddDate(0, 0, -7)
		endDate := now

		if len(args) > 0 {
			if args[0] == "last-week" {
				startDate = now.AddDate(0, 0, -7)
			} else if args[0] == "last-month" {
				startDate = now.AddDate(0, -1, 0)
			} else if t, err := parseDay(args[0]); err == nil {
				startDate = t
				endDate = t
			} else {
				return fmt.Errorf("%w, last-week or last-month", err)
			}
		}

		if err := dayFlags(cmd, &startDate, &endDate); err != nil {
			return err
		}

		sessions, err := db.GetSessionsInRange(startDate, endDate)
		if err != nil {
			return err
		}

		totalHours := 0.0
		byDate := make(map[string]float64)

		for _, s := range sessions {
			if s.EndTime != nil {
				hours := s.EndTime.Sub(s.StartTime).Hours() - float64(s.BreakMinutes)/60.0
				totalHours += hours
				dateKey := s.Date.Format("2006-01-02")
				byDate[dateKey] += hours
			}
		}

		fmt.Printf("Range: %s - %s\n", startDate.Format("Jan 2, 2006"), endDate.Format("Jan 2, 2006"))
		fmt.Printf("Total: %.2f hours (%d sessions)\n", totalHours, len(sessions))
		fmt.Println("\nDaily breakdown:")
		for date, hours := range byDate {
			fmt.Printf("  %s: %.2fh\n", date, hours)
		}

		leave, err := db.GetLeaveInRange(startDate, endDate)
		if err != nil {
			return err
		}
		if len(leave) > 0 {
			fmt.Println("\nLeave:")
			for _, e := range leave {
				fmt.Printf("  %s: %s\n", e.Date.Format("2006-01-02"), describeLeave(e))
			}
		}

		return nil
	},
}

// CSV quoting preserves field boundaries but spreadsheets can still evaluate formulas.
func csvText(text string) string {
	for _, r := range text {
		if unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		if strings.ContainsRune("=+-@＝＋－＠", r) {
			return "'" + text
		}
		break
	}
	return text
}

func exportCSV(w io.Writer, sessions []storage.WorkSession, leave []storage.LeaveEntry) error {
	writer := csv.NewWriter(w)

	writer.Write([]string{"Date", "Start", "End", "Break (min)", "Hours", "Note", "Leave Type", "Leave Hours", "Project"})

	for _, s := range sessions {
		hours := 0.0
		if s.EndTime != nil {
			hours = s.EndTime.Sub(s.StartTime).Hours() - float64(s.BreakMinutes)/60.0
		}
		endStr := ""
		if s.EndTime != nil {
			endStr = s.EndTime.Format("15:04")
		}
		writer.Write([]string{
			s.Date.Format("2006-01-02"),
			s.StartTime.Format("15:04"),
			endStr,
			strconv.Itoa(s.BreakMinutes),
			fmt.Sprintf("%.2f", hours),
			csvText(s.Note),
			"",
			"",
			csvText(s.Project),
		})
	}
	for _, e := range leave {
		writer.Write([]string{
			e.Date.Format("2006-01-02"), "", "", "", "", csvText(e.Note),
			csvText(string(e.Type)), fmt.Sprintf("%.2f", e.Hours()), "",
		})
	}
	writer.Flush()
	return writer.Error()
}

func exportJSON(w io.Writer, sessions []storage.WorkSession, leave []storage.LeaveEntry) error {
	type sessionExport struct {
		Date         string  `json:"date"`
		StartTime    string  `json:"start_time"`
		EndTime      string  `json:"end_time,omitempty"`
		BreakMinutes int     `json:"break_minutes"`
		HoursWorked  float64 `json:"hours_worked"`
		Note         string  `json:"note,omitempty"`
		Project      string  `json:"project,omitempty"`
	}

	exports := make([]sessionExport, 0, len(sessions))
	for _, s := range sessions {
		hours := 0.0
		if s.EndTime != nil {
			hours = s.EndTime.Sub(s.StartTime).Hours() - float64(s.BreakMinutes)/60.0
		}
		exp := sessionExport{
			Date:         s.Date.Format("2006-01-02"),
			StartTime:    s.StartTime.Format("15:04"),
			BreakMinutes: s.BreakMinutes,
			HoursWorked:  hours,
			Note:         s.Note,
			Project:      s.Project,
		}
		if s.EndTime != nil {
			exp.EndTime = s.EndTime.Format("15:04")
		}
		exports = append(exports, exp)
	}

	type leaveExport struct {
		Date    string         `json:"date"`
		Type    work.LeaveType `json:"type"`
		Hours   float64        `json:"hours"`
		FullDay bool           `json:"full_day"`
		Note    string         `json:"note,omitempty"`
		Start   string         `json:"start_time,omitempty"`
		End     string         `json:"end_time,omitempty"`
	}
	leaveExports := make([]leaveExport, 0, len(leave))
	for _, e := range leave {
		leaveExports = append(leaveExports, leaveExport{
			Date: e.Date.Format("2006-01-02"), Type: e.Type, Hours: e.Hours(), FullDay: e.FullDay, Note: e.Note, Start: e.Start, End: e.End,
		})
	}

	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(map[string]interface{}{
		"export_date":    cfg.Now().Format("2006-01-02"),
		"total_sessions": len(sessions),
		"sessions":       exports,
		"leave":          leaveExports,
	})
}

func exportHTML(w io.Writer, sessions []storage.WorkSession, leave []storage.LeaveEntry, start, end time.Time) error {
	totalHours := 0.0
	byDate := make(map[string]float64)

	for _, s := range sessions {
		if s.EndTime != nil {
			hours := s.EndTime.Sub(s.StartTime).Hours() - float64(s.BreakMinutes)/60.0
			totalHours += hours
			byDate[s.Date.Format("2006-01-02")] += hours
		}
	}

	var out strings.Builder
	fmt.Fprintf(&out, `<!DOCTYPE html>
<html>
<head>
  `+report.HTMLMeta+`
    <title>Kairos Report</title>
    <style>
        body { font-family: system-ui, sans-serif; max-width: 800px; margin: 40px auto; padding: 20px; }
        h1 { color: #333; }
        .summary { background: #f5f5f5; padding: 20px; border-radius: 8px; margin: 20px 0; }
        table { width: 100%%; border-collapse: collapse; }
        th, td { text-align: left; padding: 12px; border-bottom: 1px solid #eee; }
        th { background: #f9f9f9; }
        .total { font-weight: bold; font-size: 1.2em; }
    </style>
</head>
<body>
    <h1>Kairos Work Report</h1>
    <p>Period: %s - %s</p>
    <div class="summary">
        <p class="total">Total Hours: %.2f</p>
        <p>Sessions: %d</p>
    </div>
    <h2>Daily Breakdown</h2>
    <table>
        <tr><th>Date</th><th>Hours</th></tr>
`, start.Format("Jan 2, 2006"), end.Format("Jan 2, 2006"), totalHours, len(sessions))

	for date, hours := range byDate {
		fmt.Fprintf(&out, "        <tr><td>%s</td><td>%.2f</td></tr>\n", date, hours)
	}

	out.WriteString("    </table>\n")
	if len(leave) > 0 {
		out.WriteString("    <h2>Leave</h2>\n    <table>\n        <tr><th>Date</th><th>Type</th><th>Time</th><th>Hours</th></tr>\n")
		for _, e := range leave {
			when := ""
			if e.Timed() {
				when = e.Start + " - " + e.End
			}
			fmt.Fprintf(&out, "        <tr><td>%s</td><td>%s</td><td>%s</td><td>%.2f</td></tr>\n", e.Date.Format("2006-01-02"), html.EscapeString(e.Type.Label()), html.EscapeString(when), e.Hours())
		}
		out.WriteString("    </table>\n")
	}
	out.WriteString(`</body>
</html>`)

	_, err := io.WriteString(w, out.String())
	return err
}

// timeFlag reads a flag for a time of day. A mistyped one must not count as "now".
func timeFlag(cmd *cobra.Command, name string) (string, error) {
	value, _ := cmd.Flags().GetString(name)
	if cmd.Flags().Changed(name) && !isValidTimeInput(value) {
		return "", fmt.Errorf("%q is not a time like 08:45, so nothing was changed", value)
	}
	return value, nil
}

func parseDay(value string) (time.Time, error) {
	day, err := time.ParseInLocation("2006-01-02", value, cfg.GetLocation())
	if err != nil {
		return day, fmt.Errorf("%q is not a date like 2027-01-15", value)
	}
	return day, nil
}

// dayFlags replaces start and end with the days from --start and --end.
func dayFlags(cmd *cobra.Command, start, end *time.Time) error {
	for name, day := range map[string]*time.Time{"start": start, "end": end} {
		if !cmd.Flags().Changed(name) {
			continue
		}
		value, _ := cmd.Flags().GetString(name)
		var err error
		if *day, err = parseDay(value); err != nil {
			return err
		}
	}
	if start.After(*end) {
		return fmt.Errorf("the start %s is after the end %s", start.Format("2006-01-02"), end.Format("2006-01-02"))
	}
	return nil
}

func isValidTimeInput(input string) bool {
	for _, format := range []string{"15:04", "3:04", "15:04:05", "3:04:05"} {
		if _, err := time.Parse(format, input); err == nil {
			return true
		}
	}
	return false
}

func init() {
	editCmd.Flags().IntP("break", "b", 0, "Break time in minutes")
	editCmd.Flags().StringP("note", "n", "", "Add a note")
	editCmd.Flags().StringP("time", "t", "", "Override start time (HH:MM)")
	editCmd.Flags().StringP("end", "e", "", "Override end time (HH:MM)")

	addConfirmFlags(deleteCmd)

	clockinCmd.Flags().StringP("time", "t", "", "Override start time (HH:MM)")

	clockoutCmd.Flags().StringP("time", "t", "", "Override end time (HH:MM)")
	clockoutCmd.Flags().IntP("break", "b", -1, "Override break time in minutes")

	// Export command
	exportCmd.Flags().StringP("format", "f", "csv", "Output format: md, csv, json, html")
	exportCmd.Flags().StringP("start", "s", "", "Start date (YYYY-MM-DD)")
	exportCmd.Flags().StringP("end", "e", "", "End date (YYYY-MM-DD)")
	exportCmd.Flags().StringP("output", "o", "", "Output file (stdout if empty)")

	// Range command
	rangeCmd.Flags().StringP("start", "s", "", "Start date (YYYY-MM-DD)")
	rangeCmd.Flags().StringP("end", "e", "", "End date (YYYY-MM-DD)")
}
