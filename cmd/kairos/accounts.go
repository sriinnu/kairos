package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/kairos/internal/presets"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
	"github.com/spf13/cobra"
)

var accountsCmd = &cobra.Command{
	Use:     "accounts",
	Aliases: []string{"account"},
	Short:   "Show leave accounts: what is left, planned and taken",
	Long: `Show leave accounts with their balance in hours and days.

Enter what your company shows you once, with the day it is from. Kairos takes off
leave from then on and adds new leave by the rules of the account. The account
for time off is your overtime balance.

  kairos accounts preset AT                     # start with what is usual in Austria
  kairos accounts set vacation --left 150,5     # what is left today
  kairos accounts set "Casual leave" --yearly 8d --accrual yearly`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(trackerService.Accounts()) == 0 {
			fmt.Println("No leave accounts yet. Start with \"kairos accounts preset AT\" or \"kairos accounts set vacation --left 150\".")
			return nil
		}
		return printAccounts(true)
	},
}

var accountsSetCmd = &cobra.Command{
	Use:   "set <name>",
	Short: "Add an account, or change its balance or rules",
	Long: `Add an account, or change its balance or rules. What you leave out stays as it is.

Lengths are hours such as 150.5, 150,5 or 7:42, or days and weeks such as 25d and 5w.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		a := tracker.Account{Name: args[0]}
		if leaveType, err := work.ParseLeaveType(args[0]); err == nil {
			a = tracker.Account{Type: leaveType, Name: leaveType.Label()}
			if known := trackerService.Account(leaveType); known != nil {
				a = *known
			}
		}
		length := func(flag string) (*int64, error) {
			text, _ := cmd.Flags().GetString(flag)
			d, err := work.ParseHours(text, trackerService.AverageDay(), trackerService.Week())
			if err != nil {
				return nil, fmt.Errorf("--%s: %w", flag, err)
			}
			seconds := int64(d / time.Second)
			return &seconds, nil
		}
		changed := cmd.Flags().Changed
		now := trackerService.Now()

		afterPlanned, _ := cmd.Flags().GetBool("after-planned")
		if (changed("on") || changed("earned") || afterPlanned) && !changed("left") {
			return fmt.Errorf("--on, --earned and --after-planned need --left as well")
		}
		if changed("left") {
			left, err := length("left")
			if err != nil {
				return err
			}
			on := now
			if text, _ := cmd.Flags().GetString("on"); text != "" {
				if on, err = parseLeaveDate(text); err != nil {
					return err
				}
			}
			a.Opening, a.Since, a.Earned = *left, on.Format("2006-01-02"), nil
			if changed("earned") {
				if a.Earned, err = length("earned"); err != nil {
					return err
				}
			}
		}
		if a.Type == work.LeaveTimeOff && (changed("yearly") || changed("accrual") || changed("carry-max") || changed("year-start") || changed("earned")) {
			return fmt.Errorf("%s is your overtime balance, so it only has --left and --on", terminalText(a.Name))
		}
		if changed("yearly") {
			yearly, err := length("yearly")
			if err != nil {
				return err
			}
			a.Yearly = *yearly
			if a.Accrual == tracker.AccrualNone {
				a.Accrual = tracker.AccrualYearly
			}
		}
		if changed("accrual") {
			accrual, _ := cmd.Flags().GetString("accrual")
			if accrual == "none" {
				accrual = ""
			}
			a.Accrual = tracker.Accrual(accrual)
		}
		if changed("year-start") {
			a.YearStart, _ = cmd.Flags().GetString("year-start")
		}
		if changed("carry-max") {
			if text, _ := cmd.Flags().GetString("carry-max"); text == "all" {
				a.CarryMax = nil
			} else {
				carry, err := length("carry-max")
				if err != nil {
					return err
				}
				a.CarryMax = carry
			}
		}
		if changed("name") {
			a.Name, _ = cmd.Flags().GetString("name")
		}
		if (changed("year-start") || changed("carry-max")) && a.Yearly == 0 {
			return fmt.Errorf("--year-start and --carry-max need the leave of a year, with --yearly")
		}
		saved, err := trackerService.SaveAccount(a, afterPlanned, now)
		if err != nil {
			return err
		}
		return printAccount(saved.Type, true)
	},
}

var accountsRemoveCmd = &cobra.Command{
	Use:     "remove <name>",
	Aliases: []string{"delete", "rm"},
	Short:   "Remove an account; recorded leave stays",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		leaveType, err := work.ParseLeaveType(args[0])
		if err != nil {
			return err
		}
		if trackerService.Account(leaveType) == nil {
			return fmt.Errorf("there is no such account")
		}
		name := terminalText(leaveType.Label())
		fmt.Printf("This removes the account %s with its rules. Leave that you recorded stays.\n", name)
		if !confirmed(cmd, "Remove it?") {
			return nil
		}
		if err := deleting(func() error { return trackerService.RemoveAccount(leaveType) }); err != nil {
			return err
		}
		fmt.Printf("Removed the account %s. Leave that you recorded is still there.\n", name)
		printUndoDelete()
		return nil
	},
}

var accountsPresetCmd = &cobra.Command{
	Use:   "preset [country]",
	Short: "Add the accounts that are usual in a country",
	Long: `Add the accounts that are usual in a country, or list the countries.

They are starting points, not legal advice. Change them to what your contract says.
Accounts that you already have stay as they are.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			for _, p := range presets.All() {
				fmt.Printf("  %s  %-15s %s\n", p.Country, p.Name, p.Summary)
			}
			return nil
		}
		preset, err := presets.For(args[0])
		if err != nil {
			return err
		}
		added, err := trackerService.AddPreset(preset.Country, trackerService.Now())
		if err != nil {
			return err
		}
		if len(added) == 0 {
			fmt.Printf("You already have the accounts that are usual in %s.\n", preset.Name)
			return nil
		}
		for _, a := range added {
			fmt.Printf("Added %s%s\n  %s\n", a.Name, describeRules(a), a.Note)
		}
		fmt.Println("\nThese are starting points, not legal advice. Sources:")
		for _, source := range preset.Sources {
			fmt.Printf("  %s: %s\n", source.Title, source.URL)
		}
		fmt.Println("\nNow enter what you have left, such as: kairos accounts set vacation --left 150")
		return nil
	},
}

func printAccounts(rules bool) error {
	states, err := trackerService.AccountStates(trackerService.Now())
	if err != nil {
		return err
	}
	for _, s := range states {
		fmt.Println(describeAccount(s))
		if rules {
			if text := describeRules(s.Account); text != "" {
				fmt.Printf("  %s\n", strings.TrimPrefix(text, ": "))
			}
		}
	}
	return nil
}

func printAccount(leaveType work.LeaveType, rules bool) error {
	states, err := trackerService.AccountStates(trackerService.Now())
	if err != nil {
		return err
	}
	for _, s := range states {
		if s.Type == leaveType {
			fmt.Println(describeAccount(s))
			if text := describeRules(s.Account); rules && text != "" {
				fmt.Printf("  %s\n", strings.TrimPrefix(text, ": "))
			}
		}
	}
	return nil
}

// printLeft shows an account with a balance after leave was recorded.
func printLeft(leaveType work.LeaveType) error {
	if trackerService.Account(leaveType) == nil {
		return nil
	}
	return printAccount(leaveType, false)
}

func describeAccount(s tracker.AccountState) string {
	parts := []string{fmt.Sprintf("taken %s, planned %s", hoursAndDays(s.Taken), hoursAndDays(s.Planned))}
	if s.Known {
		parts = append([]string{hoursAndDays(s.Left) + " left"}, parts...)
	} else {
		parts = append(parts, "enter what is left with --left")
	}
	if s.Earned != nil {
		parts = append(parts, "earned so far "+hoursAndDays(*s.Earned))
	}
	if s.Later > 0 {
		parts = append(parts, "planned for the next leave year "+hoursAndDays(s.Later))
	}
	if s.Lapses > 0 {
		parts = append(parts, fmt.Sprintf("%s lapse after %s", hoursAndDays(s.Lapses), s.YearEnd.Format("2 Jan 2006")))
	}
	if s.Type == work.LeaveTimeOff {
		parts = append(parts, "this is your overtime balance")
	}
	return terminalText(s.Name + ": " + strings.Join(parts, " | "))
}

func describeRules(a tracker.Account) string {
	if a.Accrual == tracker.AccrualNone {
		return ""
	}
	start, _ := time.Parse("01-02", a.YearStart)
	text := fmt.Sprintf(": %s a year, added %s, leave year from %s", hoursAndDays(time.Duration(a.Yearly)*time.Second), a.Accrual, start.Format("2 January"))
	if a.CarryMax != nil {
		text += fmt.Sprintf(", at most %s carried over", hoursAndDays(time.Duration(*a.CarryMax)*time.Second))
	}
	return text
}

// hoursAndDays writes a length as "150.50h (19.5 days)".
func hoursAndDays(d time.Duration) string {
	// Company lists have three decimals, so -1.235 must not look like another number.
	text := strings.TrimSuffix(fmt.Sprintf("%.3f", d.Hours()), "0") + "h"
	if day := trackerService.AverageDay(); day > 0 && d != 0 {
		text += fmt.Sprintf(" (%.1f days)", d.Hours()/day.Hours())
	}
	return text
}

func init() {
	addConfirmFlags(accountsRemoveCmd)
	flags := accountsSetCmd.Flags()
	flags.String("left", "", "What is left")
	flags.String("on", "", "The day whose morning --left is from (default: today)")
	flags.Bool("after-planned", false, "--left is already without the leave that is planned")
	flags.String("earned", "", "The part earned so far this year, if your company shows it")
	flags.String("yearly", "", "New leave a year")
	flags.String("accrual", "", "When it is added: yearly, monthly or none")
	flags.String("year-start", "", "First day of the leave year as MM-DD (default: 01-01)")
	flags.String("carry-max", "", "What can be taken into a new year at most, 0 or all")
	flags.String("name", "", "A new name, such as PTO")
	accountsCmd.AddCommand(accountsSetCmd, accountsRemoveCmd, accountsPresetCmd)
	rootCmd.AddCommand(accountsCmd)
}
