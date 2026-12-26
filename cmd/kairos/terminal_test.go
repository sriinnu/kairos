package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/transfer"
	"github.com/spf13/cobra"
)

func TestTerminalDisplayEscapesSavedControls(t *testing.T) {
	note := "Plan\n\t\r\x1b\u009b\u202e\u2069\u2028\u2029"
	session := storage.WorkSession{ID: "test\x1b", Note: note, Project: "డెమో 🪴"}
	for _, line := range []string{describeSession(session), noteSuffix(note), describeHoliday(&storage.Holiday{Name: note})} {
		if strings.ContainsAny(line, note[4:]) || !strings.Contains(line, "Plan\\n") || !strings.Contains(line, "\\u202e") {
			t.Errorf("unsafe or lost text in %q", line)
		}
	}
	if !strings.Contains(describeSession(session), session.Project) || session.Label() != session.Project+": "+note {
		t.Fatal("display changed stored data or printable text")
	}
	if shortID("x") != "x" || shortID("0123456789") != "01234567" {
		t.Fatal("short IDs changed")
	}
}

func TestImportedArchiveTerminalOutput(t *testing.T) {
	path := isolatedCLI(t)
	if err := rootCmd.PersistentPreRunE(statusCmd, nil); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(path), "history")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "2026-01.md")
	const controls = "\x1b\x07\t\r\u009b\u202e\u2069\u2028\u2029"
	const visible = `\x1b\a\t\r\u009b\u202e\u2069\u2028\u2029`
	const markdown = "# డెమో 🪴\n\n## Summary\r\n| Worked | 8h" + controls + " |\n"
	if err := os.WriteFile(archive, []byte(markdown), 0600); err != nil {
		t.Fatal(err)
	}
	k := allData()
	file, err := k.Export(nil, cfg.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(archive); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Import(file, transfer.Options{Mode: transfer.Merge}, nil, cfg.Now()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cmd  *cobra.Command
		args []string
		want string
	}{
		{archiveShowCmd, []string{"2026-01"}, "# డెమో 🪴\n\n## Summary\n| Worked | 8h"},
		{historyCmd, nil, "డెమో 🪴:\n  | Worked | 8h"},
	} {
		var output bytes.Buffer
		cmd := &cobra.Command{}
		cmd.SetOut(&output)
		if err := tc.cmd.RunE(cmd, tc.args); err != nil {
			t.Fatal(err)
		}
		got := output.String()
		if strings.ContainsAny(got, controls) || !strings.Contains(got, tc.want+visible+" |\n") {
			t.Errorf("%s emitted %q", tc.cmd.Name(), got)
		}
	}
	stored, err := os.ReadFile(archive)
	if err != nil || string(stored) != markdown {
		t.Fatalf("stored Markdown changed: %q, %v", stored, err)
	}
	exported, err := k.Export(nil, cfg.Now())
	if err != nil {
		t.Fatal(err)
	}
	contents, err := transfer.Read(exported)
	if err != nil || contents.Archive["2026-01.md"] != markdown {
		t.Fatalf("export did not preserve the original Markdown: %v", err)
	}
}

func TestAIResponseTreatsProviderTextAsData(t *testing.T) {
	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	const text = "డెమో 🪴\n\t\r\x1b\u009b\u202e\u2069\u2028\u2029"
	if err := printAIResponse(cmd, text); err != nil {
		t.Fatal(err)
	}
	if want := "డెమో 🪴\\n\\t\\r\\x1b\\u009b\\u202e\\u2069\\u2028\\u2029\n"; out.String() != want {
		t.Errorf("provider answer was %q", out.String())
	}
}

func TestConfigEscapesPreviouslyStoredModel(t *testing.T) {
	isolatedCLI(t)
	if err := rootCmd.PersistentPreRunE(statusCmd, nil); err != nil {
		t.Fatal(err)
	}
	cfg.OllamaModel = "model\n\u202e"
	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	if err := configCmd.RunE(cmd, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "model\\n\\u202e") {
		t.Errorf("unexpected config text %q", out.String())
	}
}
