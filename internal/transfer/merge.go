package transfer

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"time"

	"github.com/kairos/internal/storage"
)

// backupPreference is a folder on one computer, so it never moves.
const backupPreference = "backup"

// accountsPreference is the list of leave accounts. Leave has only the type of its
// account, so without the account it would lose its name.
const accountsPreference = "leave_accounts"

// Skipped is an entry in the file that was left out, because this computer has
// something else at that time.
type Skipped struct {
	Date  string `json:"date"`
	Start string `json:"start,omitempty"` // HH:MM, empty for leave
	End   string `json:"end,omitempty"`   // empty for leave or a running session
}

// Changes is what a merge does. Entries are sessions and leave.
type Changes struct {
	Added    int       `json:"added"`
	Updated  int       `json:"updated"`
	Same     int       `json:"same"`
	Newer    int       `json:"newer"`    // in both, and the one here is newer
	OnlyHere int       `json:"onlyHere"` // not in the file
	Skipped  []Skipped `json:"skipped"`
}

// span is when a session was, in whole minutes as Kairos shows them.
type span struct{ from, to int64 }

func spanOf(r storage.SessionRow, now time.Time) span {
	start, end, _ := r.Times()
	if end == nil {
		// Two sessions can't run at once, so this overlaps any other running one.
		end = &now
		if now.Before(start) {
			end = &start
		}
		return span{start.Unix() / 60, end.Unix()/60 + 1}
	}
	return span{start.Unix() / 60, end.Unix() / 60}
}

func (s span) overlaps(other span) bool { return s.from < other.to && other.from < s.to }

// merge adds what is in the file to what is here. Nothing is counted twice, also
// not when the same hours were typed in on both computers.
func merge(here, file *storage.Snapshot, settings bool, now time.Time, loc *time.Location) (*storage.Snapshot, Changes) {
	changes := Changes{Skipped: []Skipped{}}
	next := *here
	mergeSessions(&next, file, &changes, now, loc)
	mergeLeave(&next, file, &changes)

	known := make(map[string]int)
	next.Holidays = slices.Clone(here.Holidays)
	for i, h := range next.Holidays {
		known[h.Date] = i
	}
	for _, h := range file.Holidays {
		if i, ok := known[h.Date]; !ok {
			next.Holidays = append(next.Holidays, h)
		} else if settings {
			next.Holidays[i] = h
		}
	}

	next.Memories = slices.Clone(here.Memories)
	byKey := make(map[string]int, len(here.Memories)+len(file.Memories))
	for i, m := range here.Memories {
		byKey[m.Key] = i
	}
	for _, m := range file.Memories {
		if i, ok := byKey[m.Key]; !ok {
			byKey[m.Key] = len(next.Memories)
			next.Memories = append(next.Memories, m)
		} else if later(m.UpdatedAt, next.Memories[i].UpdatedAt) {
			next.Memories[i] = m
		}
	}

	next.Preferences = movedPreferences(here, file)
	first, second := file, here
	if settings {
		next.PastPlans = file.PastPlans
	} else {
		first, second = here, file
		// What was never set here still comes from there.
		for name, value := range here.Preferences {
			next.Preferences[name] = value
		}
	}
	if accounts := mergeAccounts(first.Preferences[accountsPreference], second.Preferences[accountsPreference]); accounts != nil {
		next.Preferences[accountsPreference] = accounts
	}
	return &next, changes
}

// mergeAccounts keeps the first list and adds the accounts that only the second
// has, just as they are. It returns nil if there is nothing to put together.
func mergeAccounts(first, second json.RawMessage) json.RawMessage {
	var accounts, others []json.RawMessage
	if json.Unmarshal(first, &accounts) != nil || json.Unmarshal(second, &others) != nil {
		return nil
	}
	typeOf := func(account json.RawMessage) string {
		var a struct {
			Type string `json:"type"`
		}
		json.Unmarshal(account, &a)
		return a.Type
	}
	known := make(map[string]bool)
	for _, account := range accounts {
		known[typeOf(account)] = true
	}
	for _, account := range others {
		if !known[typeOf(account)] {
			accounts = append(accounts, account)
		}
	}
	merged, err := json.Marshal(accounts)
	if err != nil {
		return nil
	}
	return merged
}

func later(a, b string) bool {
	first, _ := time.Parse(time.RFC3339, a)
	second, _ := time.Parse(time.RFC3339, b)
	return first.After(second)
}

// movedPreferences are those of the file, but this computer keeps its own backup
// folder.
func movedPreferences(here, file *storage.Snapshot) map[string]json.RawMessage {
	preferences := make(map[string]json.RawMessage)
	for name, value := range file.Preferences {
		if name != backupPreference {
			preferences[name] = value
		}
	}
	if own, ok := here.Preferences[backupPreference]; ok {
		preferences[backupPreference] = own
	}
	return preferences
}

func mergeSessions(next *storage.Snapshot, file *storage.Snapshot, changes *Changes, now time.Time, loc *time.Location) {
	inFile := make(map[string]bool)
	for _, r := range file.Sessions {
		inFile[r.ID] = true
	}
	next.Sessions = slices.Clone(next.Sessions)
	known := make(map[string]int)
	var own []span // of sessions that are only here
	for i, r := range next.Sessions {
		known[r.ID] = i
		if !inFile[r.ID] {
			own = append(own, spanOf(r, now))
		}
	}
	matched := make(map[span]bool)

	for _, r := range file.Sessions {
		i, both := known[r.ID]
		if both && reflect.DeepEqual(r, next.Sessions[i]) {
			changes.Same++
			continue
		}
		if both && newer(next.Sessions[i], r) {
			changes.Newer++
			continue
		}
		at := spanOf(r, now)
		if !both && r.End != "" && slices.Contains(own, at) {
			matched[at] = true
			changes.Same++
			continue
		}
		if slices.ContainsFunc(own, at.overlaps) {
			start, end, _ := r.Times()
			skipped := Skipped{Date: start.In(loc).Format("2006-01-02"), Start: start.In(loc).Format("15:04")}
			if end != nil {
				skipped.End = end.In(loc).Format("15:04")
			}
			changes.Skipped = append(changes.Skipped, skipped)
			continue
		}
		if both {
			next.Sessions[i] = r
			changes.Updated++
		} else {
			next.Sessions = append(next.Sessions, r)
			changes.Added++
		}
	}
	changes.OnlyHere += len(own) - len(matched)
}

// newer reports whether the session here is a later version of the one in the
// file. An end is only ever added, so an ended session is later than a running one.
func newer(here, file storage.SessionRow) bool {
	if (here.End == "") != (file.End == "") {
		return here.End != ""
	}
	return here.ChangedAt > file.ChangedAt
}

func mergeLeave(next *storage.Snapshot, file *storage.Snapshot, changes *Changes) {
	inFile := make(map[string]bool)
	for _, r := range file.Leave {
		inFile[r.ID] = true
	}
	next.Leave = slices.Clone(next.Leave)
	known := make(map[string]int)
	own := make(map[string][]storage.LeaveRow) // that is only here, by date
	for i, r := range next.Leave {
		known[r.ID] = i
		if !inFile[r.ID] {
			own[r.Date] = append(own[r.Date], r)
			changes.OnlyHere++
		}
	}
	for _, r := range file.Leave {
		i, both := known[r.ID]
		alike := func(other storage.LeaveRow) bool {
			return other.Type == r.Type && other.Minutes == r.Minutes && other.Start == r.Start && other.End == r.End
		}
		switch {
		case both && next.Leave[i] == r:
			changes.Same++
		case both:
			next.Leave[i] = r
			changes.Updated++
		case slices.ContainsFunc(own[r.Date], alike):
			changes.Same++
			changes.OnlyHere--
		case len(own[r.Date]) > 0:
			changes.Skipped = append(changes.Skipped, Skipped{Date: r.Date})
		default:
			next.Leave = append(next.Leave, r)
			changes.Added++
		}
	}
	changes.OnlyHere = max(0, changes.OnlyHere)
}

// Totals describes the hours on one side, so that both can be compared.
type Totals struct {
	Sessions int    `json:"sessions"`
	Leave    int    `json:"leave"`
	Holidays int    `json:"holidays"` // own ones, and public ones that were changed
	Projects int    `json:"projects"`
	Minutes  int    `json:"minutes"` // worked in ended sessions, without breaks
	From     string `json:"from"`    // first and last day, or empty
	To       string `json:"to"`
	// RunningSince is set if a session has no end yet.
	RunningSince *time.Time `json:"runningSince"`
}

func totalsOf(s *storage.Snapshot, loc *time.Location) Totals {
	t := Totals{Sessions: len(s.Sessions), Leave: len(s.Leave), Holidays: len(s.Holidays)}
	projects := make(map[string]bool)
	day := func(date string) {
		if t.From == "" || date < t.From {
			t.From = date
		}
		if date > t.To {
			t.To = date
		}
	}
	for _, r := range s.Sessions {
		start, end, _ := r.Times()
		start = start.In(loc)
		day(start.Format("2006-01-02"))
		if r.Project != "" {
			projects[r.Project] = true
		}
		if end == nil {
			t.RunningSince = &start
			continue
		}
		t.Minutes += int(math.Round(end.Sub(start).Minutes())) - r.BreakMinutes
	}
	for _, r := range s.Leave {
		day(r.Date)
	}
	t.Projects = len(projects)
	return t
}
