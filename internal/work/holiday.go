package work

// HolidayKind tells public holidays from the person's own ones, such as a
// festival or a day the company gives.
type HolidayKind string

const (
	HolidayPublic HolidayKind = "public"
	HolidayOwn    HolidayKind = "own"
)
