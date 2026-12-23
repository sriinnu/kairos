package main

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/kairos/internal/config"
	"github.com/kairos/internal/work"
	"github.com/spf13/cobra"
)

var setupCmd = &cobra.Command{
	Use:   "setup",
	Short: "Set the weekly hours, time zone and AI provider",
	Long: `Set the weekly hours, time zone and AI provider.

With --interactive, Kairos asks for each of them. Otherwise only the settings that
you give as flags change.

Hours for single days and lunch are in the settings of the browser extension.`,
	Example: `  kairos setup --interactive
  kairos setup --timezone Europe/Vienna --provider ollama`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		choice := setupChoice{goal: cfg.Schedule().WeeklyHours()}
		if interactive, _ := cmd.Flags().GetBool("interactive"); interactive {
			ok, err := askSetup(os.Stdin, os.Stdout, cfg, &choice)
			if err != nil {
				return err
			}
			if !ok {
				fmt.Println("Nothing was changed.")
				return nil
			}
			return saveSetup(choice)
		}

		given := false
		for flag, target := range map[string]*string{"timezone": &choice.TimeZone, "provider": &choice.provider} {
			if cmd.Flags().Changed(flag) {
				*target, _ = cmd.Flags().GetString(flag)
				given = true
			}
		}
		if cmd.Flags().Changed("goal") {
			choice.goal, _ = cmd.Flags().GetFloat64("goal")
			if err := checkGoal(choice.goal); err != nil {
				return err
			}
			given = true
		}
		if !given {
			return fmt.Errorf("say what to change with --goal, --timezone or --provider, or use --interactive")
		}
		if choice.TimeZone != "" {
			if err := checkTimeZone(choice.TimeZone); err != nil {
				return err
			}
		}
		if choice.provider != "" {
			if err := checkProvider(choice.provider); err != nil {
				return err
			}
		}
		return saveSetup(choice)
	},
}

type setupChoice struct {
	config.Assistant
	provider string
	goal     float64
}

// askSetup asks for each setting. Enter keeps the one shown. It reports whether to
// save them.
func askSetup(in io.Reader, out io.Writer, current *config.Config, choice *setupChoice) (bool, error) {
	reader := bufio.NewReader(in)
	ask := func(question, now string, check func(string) error) (string, error) {
		for {
			fmt.Fprintf(out, "%s [%s]: ", question, now)
			line, err := reader.ReadString('\n')
			answer := strings.TrimSpace(line)
			if err != nil && (err != io.EOF || answer == "") {
				fmt.Fprintln(out)
				return "", fmt.Errorf("setup was cancelled, so nothing was changed")
			}
			if answer == "" {
				return now, nil
			}
			problem := check(answer)
			if problem == nil {
				return answer, nil
			}
			fmt.Fprintf(out, "  %v\n", problem)
		}
	}

	fmt.Fprintln(out, "Kairos setup. Press Enter to keep what is in brackets.")
	goal, err := ask("Hours per week", strconv.FormatFloat(choice.goal, 'f', -1, 64), func(s string) error {
		hours, err := parseHours(s)
		if err != nil {
			return err
		}
		return checkGoal(hours)
	})
	if err != nil {
		return false, err
	}
	choice.goal, _ = parseHours(goal)
	if choice.TimeZone, err = ask("Time zone, such as Europe/Vienna", current.TimeZone, checkTimeZone); err != nil {
		return false, err
	}
	if choice.provider, err = ask("AI provider: ollama, openai, claude or gemini", string(current.AIProvider), checkProvider); err != nil {
		return false, err
	}
	if config.AIProvider(strings.ToLower(choice.provider)) == config.ProviderOllama {
		if choice.OllamaURL, err = ask("Address of Ollama", current.OllamaURL, checkURL); err != nil {
			return false, err
		}
		if choice.OllamaModel, err = ask("Ollama model", current.OllamaModel, func(string) error { return nil }); err != nil {
			return false, err
		}
	}
	answer, err := ask("Save these settings? yes or no", "yes", func(s string) error {
		switch strings.ToLower(s) {
		case "y", "yes", "n", "no":
			return nil
		}
		return fmt.Errorf("please answer yes or no")
	})
	return strings.HasPrefix(strings.ToLower(answer), "y"), err
}

func saveSetup(choice setupChoice) error {
	choice.Provider = config.AIProvider(strings.ToLower(choice.provider))

	hoursFrom := ""
	// Without a change, the hours of each day stay exactly as they are.
	if schedule := cfg.Schedule(); math.Abs(choice.goal-schedule.WeeklyHours()) > 0.001 {
		schedule = withWeeklyHours(schedule, choice.goal)
		if err := schedule.Validate(); err != nil {
			return err
		}
		now := cfg.Now()
		monday := now.AddDate(0, 0, -(int(now.Weekday())+6)%7)
		if err := trackerService.ChangePlan(schedule, monday, now); err != nil {
			return err
		}
		if err := config.SaveSchedule(schedule); err != nil {
			return err
		}
		hoursFrom = ", from this week on"
	}
	if err := config.SaveAssistant(choice.Assistant); err != nil {
		return err
	}

	saved, err := config.Load()
	if err != nil {
		return err
	}
	fmt.Printf("Saved in %s\n", config.Path())
	fmt.Printf("  Hours:       %gh a week%s | %s\n", saved.Schedule().WeeklyHours(), hoursFrom, saved.Schedule())
	fmt.Printf("  Time zone:   %s\n", saved.TimeZone)
	fmt.Printf("  AI provider: %s\n", saved.AIProvider)
	if !saved.IsConfigured() {
		fmt.Printf("To use %s, add your key to that file as %s.\n", saved.AIProvider, keySetting[saved.AIProvider])
	}
	return nil
}

var keySetting = map[config.AIProvider]string{
	config.ProviderOpenAI: "OpenAIAPIKey",
	config.ProviderClaude: "ClaudeAPIKey",
	config.ProviderGemini: "GeminiAPIKey",
}

// withWeeklyHours makes every day longer or shorter by the same share, and leaves
// lunch as it is.
func withWeeklyHours(s work.Schedule, hours float64) work.Schedule {
	if hours == work.WeeklyGoalHours {
		usual := work.NewSchedule(hours, work.DefaultDailyHours)
		for i := range s.Days {
			s.Days[i].Hours = usual.Days[i].Hours
		}
		return s
	}
	share := hours / s.WeeklyHours()
	last, rest := 0, hours
	for i := range s.Days {
		if s.Days[i].Hours > 0 {
			s.Days[i].Hours = math.Round(s.Days[i].Hours*share*100) / 100
			rest -= s.Days[i].Hours
			last = i
		}
	}
	// What rounding left over goes to the last work day.
	s.Days[last].Hours = math.Round((s.Days[last].Hours+rest)*100) / 100
	return s
}

func parseHours(text string) (float64, error) {
	hours, err := strconv.ParseFloat(strings.Replace(text, ",", ".", 1), 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number like 38.5", text)
	}
	return hours, nil
}

func checkGoal(hours float64) error {
	if !(hours >= 1 && hours <= 100) {
		return fmt.Errorf("the hours per week must be between 1 and 100")
	}
	return nil
}

func checkTimeZone(name string) error {
	if strings.EqualFold(name, "local") {
		return nil
	}
	if _, ok := config.ParseTimeZone(name); !ok {
		return fmt.Errorf("%q is not a time zone like Europe/Vienna or UTC+01:00", name)
	}
	return nil
}

func checkProvider(name string) error {
	switch config.AIProvider(strings.ToLower(name)) {
	case config.ProviderOllama, config.ProviderOpenAI, config.ProviderClaude, config.ProviderGemini:
		return nil
	}
	return fmt.Errorf("%q is not ollama, openai, claude or gemini", name)
}

func checkURL(address string) error {
	if u, err := url.Parse(address); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("%q is not an address like http://localhost:11434", address)
	}
	return nil
}

func init() {
	setupCmd.Flags().BoolP("interactive", "i", false, "Ask for each setting")
	setupCmd.Flags().Float64("goal", work.WeeklyGoalHours, "Hours per week")
	setupCmd.Flags().String("timezone", "", "Time zone, such as Europe/Vienna")
	setupCmd.Flags().String("provider", "", "AI provider (ollama, openai, claude, gemini)")
}
