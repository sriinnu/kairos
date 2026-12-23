package browser

import (
	"strings"
	"testing"

	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
)

func country(code, region string) Request {
	return Request{Action: "saveCountry", Country: &tracker.Country{Code: code, Region: region}}
}

func TestPublicHolidayLowersThePlan(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	// Epiphany, 6 January 2026, is a Tuesday and free in Austria.
	f.ask(Request{Action: "addLeave", Date: "2026-01-05", Leave: NewLeave{Type: "vacation", Until: "2026-01-07"}})
	f.ask(Request{Action: "saveBalance", Balance: &NewBalance{Since: "2026-01-05"}})
	req := country("AT", "")
	req.Date = "2026-01-06"
	res := f.ask(req)
	tuesday := res.Day.Week[1]
	if h := tuesday.Holiday; h == nil || h.Name != "Epiphany" || h.Kind != work.HolidayPublic || tuesday.TargetSeconds != 0 || tuesday.LeaveSeconds != 0 {
		t.Fatalf("Tuesday = %+v, holiday %+v", tuesday, h)
	}
	if week := f.ask(Request{Action: "report", Unit: "week", Date: "2026-01-06"}).Report; week.Total.LeaveSeconds != hours(2*planned) ||
		len(week.Holidays) != 1 || !strings.Contains(week.Markdown, "| Tue 6 Jan | Epiphany | Public |") {
		t.Fatalf("week = %+v", week)
	}
	// Thursday, Friday, Monday and Tuesday have nothing recorded.
	if got := res.Status.Balance; got.Seconds != hours(-4*planned) || got.EmptyDays != 4 {
		t.Fatalf("balance = %+v", got)
	}

	// Someone who works that day has a normal day again, and the leave counts.
	res = f.ask(Request{Action: "saveHoliday", Date: "2026-01-06", Holiday: &Holiday{Date: "2026-01-06", Name: "Epiphany", Kind: work.HolidayPublic}})
	if tuesday = res.Day.Week[1]; tuesday.TargetSeconds != hours(planned) || tuesday.LeaveSeconds != hours(planned) || tuesday.Holiday.Off != 0 {
		t.Fatalf("working on the holiday: %+v", tuesday)
	}
	res = f.ask(Request{Action: "deleteHoliday", Date: "2026-01-06", Holiday: &Holiday{Date: "2026-01-06"}})
	if res.Day.Week[1].TargetSeconds != 0 {
		t.Fatalf("free again: %+v", res.Day.Week[1])
	}
	f.fails(country("XX", ""), "no holidays for the country")
	f.fails(country("AT", "BY"), "no region")
}

func TestLeaveSkipsHolidays(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	f.do(country("AT", ""))
	f.ask(Request{Action: "addLeave", Date: "2026-05-13", Leave: NewLeave{Type: "vacation", Until: "2026-05-15"}})
	if got := f.ask(Request{Action: "report", Unit: "week", Date: "2026-05-13"}).Report.Total.LeaveSeconds; got != hours(2*planned) {
		t.Fatalf("leave around Ascension Day = %d", got)
	}
	f.fails(Request{Action: "addLeave", Date: "2026-05-14", Leave: NewLeave{Type: "vacation", Until: "2026-05-14"}}, "holidays don't need leave")
}

func TestRegions(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	for _, tc := range []struct {
		country, region, date, want string
	}{
		{"DE", "", "2026-01-06", ""},
		{"DE", "BY", "2026-01-06", "Epiphany"},
		{"DE", "BY", "2026-10-03", "German Unity Day"},
		{"US", "", "2026-11-26", "Thanksgiving"},
		{"JP", "", "2026-05-06", "Substitute Holiday"},
		{"IN", "", "2026-11-08", "Diwali"},
		{"GB", "SCT", "2026-11-30", "Saint Andrew"},
	} {
		req := country(tc.country, tc.region)
		req.Date = tc.date
		got := ""
		for _, day := range f.ask(req).Day.Week {
			if day.Date == tc.date && day.Holiday != nil {
				got = day.Holiday.Name
			}
		}
		if !strings.Contains(got, tc.want) || (got == "") != (tc.want == "") {
			t.Errorf("%s %s on %s: %q, want %q", tc.country, tc.region, tc.date, got, tc.want)
		}
	}
}

func TestOwnHolidays(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	save := func(h Holiday) Response {
		return f.ask(Request{Action: "saveHoliday", Date: h.Date, Holiday: &h})
	}
	res := save(Holiday{Date: "2026-01-14", Name: " Pongal ", Kind: work.HolidayOwn, Off: 0.5})
	if res.Status.TargetSeconds != hours(planned/2) || res.Status.Week[2].Holiday.Name != "Pongal" {
		t.Fatalf("status = %+v", res.Status)
	}
	save(Holiday{Date: "2026-01-15", Name: "Company day", Kind: work.HolidayOwn, Off: 1, Yearly: true})

	list := f.ask(Request{Action: "holidays", Date: "2027-01-15"}).Holidays
	if len(list.Days) != 1 || list.Days[0].Date != "2027-01-15" || !list.Days[0].Yearly || len(list.Countries) != 247 {
		t.Fatalf("2027 = %+v", list.Days)
	}
	if past := f.ask(Request{Action: "holidays", Date: "2025-11-01"}).Holidays.Festivals["Diwali"]; past != "2025-10-20" {
		t.Fatalf("Diwali near a day in the past = %q", past)
	}
	if list.Festivals["Ugadi"] != "2027-04-07" {
		t.Fatalf("Ugadi = %q", list.Festivals["Ugadi"])
	}
	f.ask(Request{Action: "deleteHoliday", Holiday: &Holiday{Date: "2027-01-15"}})
	if days := f.ask(Request{Action: "holidays", Date: "2026-01-15"}).Holidays.Days; len(days) != 1 {
		t.Fatalf("2026 after deleting = %+v", days)
	}
	f.fails(Request{Action: "saveHoliday", Holiday: &Holiday{Date: "2026-01-15", Kind: work.HolidayOwn, Off: 1}}, "needs a name")
}

func TestTimeOffUsesUpOvertime(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	for date, kind := range map[string]string{"2026-01-12": "sick", "2026-01-13": "time_off"} {
		f.ask(Request{Action: "addLeave", Date: date, Leave: NewLeave{Type: kind, Until: date}})
	}
	status := f.do(Request{Action: "status"})
	if status.Balance.Seconds != hours(-planned) || status.Balance.EmptyDays != 0 {
		t.Fatalf("balance = %+v", status.Balance)
	}
	// It still lowers what is left to work this week.
	if status.GoalSeconds != hours(3*planned) {
		t.Fatalf("goal = %d", status.GoalSeconds)
	}
}

func TestImportedHolidayGetsItsName(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	res := f.ask(Request{Action: "import", Date: "2026-01-06", Import: Import{Holidays: []ImportHoliday{{Date: "2026-01-06", Name: "Public holiday"}}}})
	if tuesday := res.Day.Week[1]; tuesday.TargetSeconds != 0 || tuesday.Holiday.Name != "Public holiday" {
		t.Fatalf("after the import: %+v", tuesday)
	}
	req := country("AT", "")
	req.Date = "2026-01-06"
	if h := f.ask(req).Day.Week[1].Holiday; h.Name != "Epiphany" {
		t.Fatalf("with a country: %+v", h)
	}
}
