package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/kairos/internal/config"
	"github.com/kairos/internal/privatefile"
	"github.com/kairos/internal/transfer"
	"github.com/spf13/cobra"
)

var exportAllCmd = &cobra.Command{
	Use:   "all [file]",
	Short: "Save everything in one file for another computer",
	Long: `Save your hours, breaks, leave, holidays, projects, settings and archived months in
one file. Import it on another computer with "kairos import <file>", or in the
browser extension under Move data.

API keys are not in the file. Colors and reminders are only in a file from the
browser extension. The file isn't encrypted, so keep it to yourself.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		path := transfer.FileName(cfg.Now())
		if len(args) > 0 {
			path = args[0]
		}
		file, err := allData().Export(nil, cfg.Now())
		if err != nil {
			return err
		}
		f, err := privatefile.Create(path)
		if os.IsExist(err) {
			return fmt.Errorf("%s exists already; choose another name", path)
		}
		if err != nil {
			return err
		}
		_, err = f.Write(file)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
		if full, err := filepath.Abs(path); err == nil {
			path = full
		}
		preview, err := allData().Preview(file, cfg.Now())
		if err != nil {
			return err
		}
		fmt.Printf("Saved %s\n  %s\n", path, describeTotals(preview.File))
		fmt.Println("API keys are not in the file. Enter them on the other computer if you use them.")
		return nil
	},
}

var importCmd = &cobra.Command{
	Use:   "import <file>",
	Short: "Bring in everything from another computer",
	Long: `Bring in a file from "kairos export all" or from Export everything in the browser
extension. Without --replace or --merge it only shows what would happen, unless
there is nothing on this computer yet.

What is here now is always saved to a file first.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		file, err := transfer.ReadFile(args[0])
		if err != nil {
			return err
		}
		replace, _ := cmd.Flags().GetBool("replace")
		merge, _ := cmd.Flags().GetBool("merge")
		settings, _ := cmd.Flags().GetBool("settings")

		preview, err := allData().Preview(file, cfg.Now())
		if err != nil {
			return err
		}
		fmt.Printf("File from %s\n  %s\n", preview.Created.Format("Mon 2 Jan 2006 15:04"), describeTotals(preview.File))
		if preview.OtherTimeZone {
			fmt.Println("  It comes from another time zone, so times will show differently here.")
		}
		options := transfer.Options{Mode: transfer.Merge, Settings: settings}
		if replace || preview.Empty {
			options.Mode = transfer.Replace
		} else if !merge {
			c := preview.Merge
			fmt.Printf("This computer\n  %s\n  %d the same, %d only here\n\n", describeTotals(preview.Here), c.Same, c.OnlyHere)
			fmt.Printf("--merge    adds %d, updates %d and keeps the rest. Your settings stay, unless you add --settings\n", c.Added, c.Updated)
			fmt.Printf("--replace  makes this computer the same as the file\n\nNothing has changed yet. ")
			fmt.Printf("Run it again with --%s, which fits best here.\n", preview.Recommended)
			return nil
		}
		if options.Mode == transfer.Replace && !preview.Empty {
			fmt.Printf("This replaces what is on this computer:\n  %s\n  %d entries are only here and will go.\n", describeTotals(preview.Here), preview.Merge.OnlyHere)
			if !confirmed(cmd, "Replace it?") {
				return nil
			}
		}
		result, err := allData().Import(file, options, nil, cfg.Now())
		if err != nil {
			return err
		}
		fmt.Printf("Imported. This computer now has\n  %s\n", describeTotals(result.Now))
		for _, s := range result.Changes.Skipped {
			fmt.Printf("  Left out, because there is something else here: %s %s\n", s.Date, s.Start)
		}
		if !preview.Empty {
			fmt.Printf("To go back: kairos import --replace \"%s\"\n", allData().BeforePath(result.Before))
		}
		return nil
	},
}

func allData() *transfer.Kairos {
	return transfer.New(db, cfg.DatabasePath, cfg.Settings(), config.SaveSettings)
}

func describeTotals(t transfer.Totals) string {
	if t.Sessions+t.Leave == 0 {
		return "No work or leave yet"
	}
	text := fmt.Sprintf("%d work entries with %d:%02d h, %d of leave, from %s to %s", t.Sessions, t.Minutes/60, t.Minutes%60, t.Leave, t.From, t.To)
	if t.RunningSince != nil {
		text += fmt.Sprintf("\n  Work is still running since %s", t.RunningSince.Format("Mon 15:04"))
	}
	return text
}

func init() {
	importCmd.Flags().Bool("replace", false, "Make this computer the same as the file")
	importCmd.Flags().Bool("merge", false, "Add what is in the file to what is here")
	importCmd.Flags().Bool("settings", false, "With --merge, also take the settings from the file")
	addConfirmFlags(importCmd)
	importCmd.MarkFlagsMutuallyExclusive("replace", "merge")
	exportCmd.AddCommand(exportAllCmd)
	rootCmd.AddCommand(importCmd)
}
