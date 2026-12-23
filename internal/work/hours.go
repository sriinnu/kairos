package work

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// ParseHours reads a length of leave: hours as 150.5, 150,5 or 7:42, and days or
// weeks as 25d or 5w. A comma is a decimal comma, also in "1,235".
func ParseHours(s string, day, week time.Duration) (time.Duration, error) {
	text := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
	text = strings.Replace(text, "\u2212", "-", 1) // a minus sign copied from a page
	bad := fmt.Errorf("%q is not a number of hours like 7.5, 7:30 or 25d", s)

	if hours, minutes, found := strings.Cut(strings.TrimSuffix(text, "h"), ":"); found {
		negative := strings.HasPrefix(hours, "-")
		h, err := strconv.ParseUint(strings.TrimPrefix(hours, "-"), 10, 16)
		m, err2 := strconv.ParseUint(minutes, 10, 8)
		if err != nil || err2 != nil || m > 59 || len(minutes) != 2 {
			return 0, bad
		}
		length := time.Duration(h)*time.Hour + time.Duration(m)*time.Minute
		if negative {
			length = -length
		}
		return length, nil
	}

	unit := time.Hour
	for _, u := range []struct {
		name   string
		length time.Duration
	}{{"weeks", week}, {"week", week}, {"w", week}, {"days", day}, {"day", day}, {"d", day}, {"hours", time.Hour}, {"h", time.Hour}} {
		if rest, found := strings.CutSuffix(text, u.name); found {
			text, unit = rest, u.length
			break
		}
	}
	if strings.Count(text, ",")+strings.Count(text, ".") > 1 || strings.ContainsAny(text, "einxp_") {
		return 0, bad
	}
	value, err := strconv.ParseFloat(strings.Replace(text, ",", ".", 1), 64)
	if err != nil || math.Abs(value) > 1e5 {
		return 0, bad
	}
	return time.Duration(math.Round(value*unit.Seconds())) * time.Second, nil
}
