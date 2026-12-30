package work

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
)

// IsDisplayControl identifies characters that can change terminal layout or direction.
func IsDisplayControl(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029'
}

// LeaveType is a kind of absence from work.
type LeaveType string

const (
	LeaveVacation LeaveType = "vacation"
	LeaveSick     LeaveType = "sick"
	LeaveTimeOff  LeaveType = "time_off"
)

// LeaveTypes lists every built-in leave type in display order.
var LeaveTypes = []LeaveType{LeaveVacation, LeaveSick, LeaveTimeOff}

// addedLeave begins the id of a type that someone added.
const addedLeave = "leave-"

// leaveNames are the names that someone chose, also for built-in types.
var leaveNames = struct {
	sync.RWMutex
	names map[LeaveType]string
}{}

// SetLeaveNames replaces the chosen names.
func SetLeaveNames(names map[LeaveType]string) {
	leaveNames.Lock()
	defer leaveNames.Unlock()
	leaveNames.names = names
}

// NewLeaveType makes an id for a type that someone adds. It has no spaces, so it
// also works as a CSS class.
func NewLeaveType(name string) LeaveType {
	var id strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			id.WriteRune(r)
		case id.Len() > 0 && !strings.HasSuffix(id.String(), "-"):
			id.WriteByte('-')
		}
	}
	return LeaveType(addedLeave + strings.TrimSuffix(id.String(), "-"))
}

// BuiltIn is false for types that someone added.
func (t LeaveType) BuiltIn() bool {
	return !strings.HasPrefix(string(t), addedLeave)
}

// Valid checks the stored ID independently of the current display name.
func (t LeaveType) Valid() bool {
	id, custom := strings.CutPrefix(string(t), addedLeave)
	if custom {
		return id != "" && NewLeaveType(id) == t
	}
	return slices.Contains(LeaveTypes, t)
}

// Label returns the name shown to the user.
func (t LeaveType) Label() string {
	leaveNames.RLock()
	name := leaveNames.names[t]
	leaveNames.RUnlock()
	if name != "" {
		return name
	}
	switch t {
	case LeaveVacation:
		return "Vacation"
	case LeaveSick:
		return "Sick leave"
	case LeaveTimeOff:
		return "Time off"
	}
	return strings.TrimPrefix(string(t), addedLeave)
}

// ParseLeaveType accepts ids, chosen names, and common spellings such as
// "time-off", "timeoff" and "Sick".
func ParseLeaveType(s string) (LeaveType, error) {
	key := leaveKey(s)
	switch key {
	case "vacation":
		return LeaveVacation, nil
	case "sick", "sickleave":
		return LeaveSick, nil
	case "timeoff":
		return LeaveTimeOff, nil
	}
	leaveNames.RLock()
	defer leaveNames.RUnlock()
	for leaveType, name := range leaveNames.names {
		if key != "" && (key == leaveKey(name) || key == leaveKey(string(leaveType))) {
			return leaveType, nil
		}
	}
	return "", fmt.Errorf("unknown leave type: %q (use vacation, sick, time_off or one of your leave accounts)", s)
}

func leaveKey(s string) string {
	return strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(strings.TrimSpace(s)))
}
