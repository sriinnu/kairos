package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/config"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/transfer"
	"github.com/kairos/internal/work"
	"github.com/spf13/cobra"
)

func isolatedCLI(t *testing.T) string {
	t.Helper()
	t.Chdir(t.TempDir())
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(".kairos", 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".kairos", "data.db")
	local, err := config.Load()
	if err != nil || local.DatabasePath != path {
		t.Fatalf("expected isolated configuration in %s: %v", dir, err)
	}
	t.Cleanup(func() {
		if db != nil {
			db.Close()
		}
		db, cfg, backups, trackerService, visualizer, aiService, dataQuerier = nil, nil, nil, nil, nil, nil, nil
	})
	return path
}

func TestPrivateReports(t *testing.T) {
	isolatedCLI(t)
	if err := rootCmd.PersistentPreRunE(exportCmd, nil); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"csv", "md", "json", "html", "visualize"} {
		t.Run(format, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "report")
			cmd := &cobra.Command{}
			cmd.Flags().String("output", path, "")
			for _, existing := range []bool{false, true} {
				if existing {
					if err := os.Chmod(path, 0644); err != nil {
						t.Fatal(err)
					}
				}
				var err error
				if format == "visualize" {
					err = visualizeCmd.RunE(cmd, []string{"html"})
				} else {
					err = exportCmd.RunE(cmd, []string{format})
				}
				if err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if info.Size() == 0 || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
					t.Fatalf("size %d, mode %v", info.Size(), info.Mode())
				}
			}
		})
	}
}

func TestRecoveryWithUnreadablePreferences(t *testing.T) {
	path := isolatedCLI(t)
	for _, cmd := range []*cobra.Command{backupRestoreCmd, importCmd} {
		t.Run(cmd.Name(), func(t *testing.T) {
			bad, err := storage.New(path, time.Local)
			if err != nil {
				t.Fatal(err)
			}
			if err := bad.SetPreference("format", "bad"); err != nil {
				t.Fatal(err)
			}
			if err := bad.Close(); err != nil {
				t.Fatal(err)
			}
			if err := rootCmd.PersistentPreRunE(cmd, nil); err != nil {
				t.Fatal(err)
			}
			valid := filepath.Join(t.TempDir(), "good.db")
			src, err := storage.New(valid, cfg.GetLocation())
			if err != nil {
				t.Fatal(err)
			}
			if err := src.SetPreference("format", map[string]int{"firstDay": 1}); err != nil {
				t.Fatal(err)
			}
			if cmd == importCmd {
				data, err := transfer.New(src, valid, cfg.Settings(), nil).Export(nil, cfg.Now())
				if err != nil {
					t.Fatal(err)
				}
				valid += ".kairos"
				if err := os.WriteFile(valid, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := src.Close(); err != nil {
				t.Fatal(err)
			}
			flags := &cobra.Command{}
			flags.Flags().Bool("yes", true, "")
			flags.Flags().Bool("replace", true, "")
			if err := cmd.RunE(flags, []string{valid}); err != nil {
				t.Fatal(err)
			}
			db.Close()
			if err := rootCmd.PersistentPreRunE(statusCmd, nil); err != nil {
				t.Fatalf("reopening after %s: %v", cmd.Name(), err)
			}
			db.Close()
		})
	}
}

func TestImportedLeaveHTML(t *testing.T) {
	isolatedCLI(t)
	old := work.FirstDay()
	t.Cleanup(func() { work.SetFirstDay(old); work.SetLeaveNames(nil) })
	if err := rootCmd.PersistentPreRunE(statusCmd, nil); err != nil {
		t.Fatal(err)
	}
	now := cfg.Now()
	a := tracker.Account{Type: "leave-study", Name: "Study <b>Day</b> & café"}
	if err := db.SetPreference("leave_accounts", []tracker.Account{a}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertLeave([]storage.LeaveEntry{{Date: now, Type: a.Type, Minutes: 60}}); err != nil {
		t.Fatal(err)
	}
	k := allData()
	file, err := k.Export(nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Import(file, transfer.Options{Mode: transfer.Replace}, nil, now); err != nil {
		t.Fatal(err)
	}
	if err := trackerService.Load(now); err != nil {
		t.Fatal(err)
	}
	if a.Type.Label() != a.Name {
		t.Fatal("import changed the original name")
	}
	for _, tc := range []struct {
		command *cobra.Command
		want    string
	}{
		{exportCmd, "Study &lt;b&gt;Day&lt;/b&gt; &amp; café"},
		{visualizeCmd, "study &lt;b&gt;day&lt;/b&gt; &amp; café"},
	} {
		t.Run(tc.command.Name(), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "report.html")
			cmd := &cobra.Command{}
			cmd.Flags().String("output", path, "")
			if err := tc.command.RunE(cmd, []string{"html"}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			page := string(data)
			if !strings.Contains(page, "Content-Security-Policy") || !strings.Contains(page, "default-src 'none'") {
				t.Error("missing report content policy")
			}
			if strings.Contains(page, "<b>") || !strings.Contains(page, tc.want) {
				t.Errorf("expected literal leave label %q", tc.want)
			}
		})
	}
}
