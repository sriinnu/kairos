package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var undoCmd = &cobra.Command{
	Use:   "undo",
	Short: "Bring back what you deleted last",
	Long: `Bring back what you deleted last, here or in the browser. Run it again for the one
before. Kairos keeps the last ten.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		restored, err := db.UndoDeletion(0)
		if err != nil {
			return err
		}
		var parts []string
		for _, part := range []struct {
			count     int
			one, many string
		}{
			{restored.Sessions, "work entry", "work entries"},
			{restored.Leave, "leave entry", "leave entries"},
			{restored.Holidays, "holiday", "holidays"},
		} {
			if part.count == 1 {
				parts = append(parts, "1 "+part.one)
			} else if part.count > 1 {
				parts = append(parts, fmt.Sprintf("%d %s", part.count, part.many))
			}
		}
		if len(parts) == 0 {
			parts = append(parts, "what you deleted last")
		}
		fmt.Printf("Brought back %s.\n", strings.Join(parts, " and "))
		return nil
	},
}

// deleting runs a deletion so that "kairos undo" can bring it back.
func deleting(run func() error) error {
	_, err := db.Deleting(run)
	return err
}

func printUndoDelete() { fmt.Println("To bring it back: kairos undo") }

// addConfirmFlags adds --yes for scripts. --force was enough before; now it still
// asks, so that an old habit doesn't delete anything.
func addConfirmFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("yes", false, "Don't ask, for scripts")
	cmd.Flags().BoolP("force", "f", false, "")
	cmd.Flags().MarkHidden("force")
}

// confirmed asks a second time, after the caller has shown what will go. Only the
// whole word counts.
func confirmed(cmd *cobra.Command, question string) bool {
	if yes, _ := cmd.Flags().GetBool("yes"); yes {
		return true
	}
	fmt.Printf("%s Type yes to confirm: ", question)
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if strings.EqualFold(strings.TrimSpace(answer), "yes") {
		return true
	}
	fmt.Println("\nNothing was changed.")
	return false
}

func init() {
	rootCmd.AddCommand(undoCmd)
}
