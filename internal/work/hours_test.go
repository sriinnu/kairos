package work

import (
	"testing"
	"time"
)

func TestParseHours(t *testing.T) {
	const day, week = 7*time.Hour + 42*time.Minute, 38*time.Hour + 30*time.Minute
	for text, want := range map[string]time.Duration{
		"-1,235": -4446 * time.Second, "150,5": 541800 * time.Second, "20.05 h": 72180 * time.Second, "0": 0,
		"7:42": day, "-0:30": -30 * time.Minute, "25d": 25 * day, "2.5 days": 5 * day / 2, "5w": 5 * week, "\u22121.5": -90 * time.Minute,
	} {
		if got, err := ParseHours(text, day, week); err != nil || got != want {
			t.Errorf("%q = %s, %v; want %s", text, got, err, want)
		}
	}
	for _, text := range []string{"", "h", "abc", "1.234,5", "7:60", "7:5", "nan", "1e3", "inf", "-", "--1", "9999999"} {
		if got, err := ParseHours(text, day, week); err == nil {
			t.Errorf("%q = %s", text, got)
		}
	}
}
