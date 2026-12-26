package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
	"github.com/spf13/cobra"
)

var holidaysCmd = &cobra.Command{
	Use:   "holidays [year]",
	Short: "List public holidays and your own",
	Long: `List the holidays of a year. No work is planned on them.

Choose the country once, with --country AT, and a region such as --region BY if
it has its own holidays. Add your own holidays in the browser extension.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		now := trackerService.Now()
		if cmd.Flags().Changed("country") || cmd.Flags().Changed("region") {
			country := trackerService.Country()
			if cmd.Flags().Changed("country") {
				code, _ := cmd.Flags().GetString("country")
				country = tracker.Country{Code: strings.ToUpper(code)}
			}
			if cmd.Flags().Changed("region") {
				country.Region, _ = cmd.Flags().GetString("region")
			}
			if err := trackerService.SetCountry(country, now); err != nil {
				return fmt.Errorf("%w (use a two-letter code such as AT, IN or US)", err)
			}
		}

		year := now.Year()
		if len(args) > 0 {
			var err error
			if year, err = strconv.Atoi(args[0]); err != nil || year < 1000 || year > 9999 {
				return fmt.Errorf("invalid year: %s", args[0])
			}
		}
		found := false
		for day := time.Date(year, 1, 1, 0, 0, 0, 0, cfg.GetLocation()); day.Year() == year; day = day.AddDate(0, 0, 1) {
			if h := trackerService.HolidayOn(day); h != nil {
				found = true
				fmt.Printf("  %s  %s\n", day.Format("Mon 2006-01-02"), describeHoliday(h))
			}
		}
		if !found {
			fmt.Printf("No holidays in %d. Choose a country with --country, such as --country AT.\n", year)
		}
		return nil
	},
}

func describeHoliday(h *storage.Holiday) string {
	text := terminalText(h.Name)
	if h.Kind == work.HolidayOwn {
		text += " (own)"
	}
	switch h.Off {
	case 0:
		text += ", normal work day"
	case 0.5:
		text += ", half a day free"
	}
	return text
}

// dayOffSuffix names the holiday and the leave on a day of the week overview.
func dayOffSuffix(week *tracker.WeekProgress, day time.Time) string {
	suffix := leaveSuffix(week.OnDay(day))
	if h := trackerService.HolidayOn(day); h != nil {
		suffix = " | " + describeHoliday(h) + suffix
	}
	return suffix
}

func init() {
	holidaysCmd.Flags().String("country", "", "Country code, or \"\" for none")
	holidaysCmd.Flags().String("region", "", "Region code within the country")
	rootCmd.AddCommand(holidaysCmd)
}
