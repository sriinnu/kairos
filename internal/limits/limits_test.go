package limits

import (
	"strings"
	"testing"
)

func TestEveryCountryIsUsable(t *testing.T) {
	seen := make(map[string]bool)
	for _, c := range All() {
		if err := c.Limits.Check(); err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
		if c.Name == "" || c.Note == "" || len(c.Sources) == 0 {
			t.Errorf("%s lacks a name, note or source", c.Code)
		}
		for _, s := range c.Sources {
			if s.Title == "" || !strings.HasPrefix(s.URL, "https://") {
				t.Errorf("%s: source %+v", c.Name, s)
			}
		}
		for _, code := range append(c.Also, c.Code) {
			if seen[code] {
				t.Errorf("%s is there twice", code)
			}
			seen[code] = true
		}
	}
}

func TestFor(t *testing.T) {
	if c := For("at"); c == nil || c.Limits.Day != 720 {
		t.Errorf("Austria = %+v", c)
	}
	if c := For("SE"); c == nil || c.Code != "EU" {
		t.Errorf("Sweden = %+v", c)
	}
	if For("") != nil || For("BR") != nil {
		t.Error("an unknown country has limits")
	}
}

func TestBreakFor(t *testing.T) {
	german := For("DE").Limits
	for worked, want := range map[int]int{360: 0, 361: 30, 540: 30, 541: 45} {
		got := 0
		if b := german.BreakFor(worked); b != nil {
			got = b.Minutes
		}
		if got != want {
			t.Errorf("%d minutes of work need %d, want %d", worked, got, want)
		}
	}
}
