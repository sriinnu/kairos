package report

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

// Markdown writes the report with totals first, then months, weeks and every
// session. Worked hours and leave stay in separate columns.
func (r *Report) Markdown() string {
	var b strings.Builder
	total := r.Total()

	fmt.Fprintf(&b, "# Work hours: %s\n\n", Span(r.From, r.To))
	fmt.Fprintf(&b, "**Total worked: %s** (%.2f hours, without lunch and breaks)\n\n", Hours(total.Worked), total.Worked.Hours())
	if r.Open != nil {
		fmt.Fprintf(&b, "> The session that started on %s is still running and is not counted.\n\n",
			r.Open.StartTime.Format("Mon 2 Jan at 15:04"))
	}

	rows := [][]string{{"Days worked", fmt.Sprint(total.Days)}}
	if total.Days > 0 {
		rows = append(rows, []string{"Average per day worked", Hours(total.Worked / time.Duration(total.Days))})
	}
	rows = append(rows, []string{"Lunch", Hours(total.Lunch)}, []string{"Breaks", Hours(total.Breaks)})
	for _, leave := range r.LeaveByType() {
		rows = append(rows, []string{MarkdownCell(leave.Label), Hours(leave.Leave)})
	}
	if total.Leave > 0 {
		rows = append(rows, []string{"**Worked and leave together**", "**" + Hours(total.Worked+total.Leave) + "**"})
	}
	if o := r.Overtime; o != nil {
		until := ""
		if o.Until.Before(r.To) {
			until = " until " + o.Until.Format("2 Jan")
		}
		rows = append(rows, []string{"Compared with the plan" + until, Signed(o.Change)},
			[]string{"Overtime balance on " + o.Until.Format("2 Jan 2006"), Signed(o.Balance)})
	}
	b.WriteString("## Summary\n\n")
	table(&b, []string{"", "Hours or days"}, rows, 1)

	if len(r.Sessions) == 0 && len(r.Leave) == 0 && len(r.Holidays) == 0 {
		b.WriteString("Nothing was recorded in this period.\n")
		return b.String()
	}
	if months := r.ByMonth(); len(months) > 1 {
		b.WriteString("## By month\n\n")
		totalsTable(&b, "Month", months)
	}
	weeks := r.ByWeek()
	if len(weeks) > 1 {
		b.WriteString("## By week\n\n")
		totalsTable(&b, "Week", weeks)
	}

	if projects := r.ByProject(); len(projects) > 0 {
		b.WriteString("## By project\n\n")
		var rows [][]string
		for _, p := range projects {
			share := 0.0
			if total.Worked > 0 {
				share = 100 * float64(p.Worked) / float64(total.Worked)
			}
			rows = append(rows, []string{MarkdownCell(p.Label), fmt.Sprint(p.Days), Hours(p.Worked), fmt.Sprintf("%.2f", p.Worked.Hours()), fmt.Sprintf("%.0f%%", share)})
		}
		table(&b, []string{"Project", "Days worked", "Worked", "Decimal hours", "Share"}, rows, 1, 2, 3, 4)
	}

	if len(r.Sessions) > 0 {
		b.WriteString("## Days\n\n")
		r.writeDays(&b)
	}
	if len(r.Leave) > 0 {
		b.WriteString("## Leave\n\n")
		header := []string{"Day", "Hours", "Type", "Note"}
		timed := slices.ContainsFunc(r.Leave, storage.LeaveEntry.Timed)
		if timed {
			header = []string{"Day", "Start", "End", "Hours", "Type", "Note"}
		}
		var rows [][]string
		for _, e := range r.Leave {
			row := []string{e.Date.Format("Mon 2 Jan"), Hours(leaveLength(e)), MarkdownCell(e.Type.Label()), MarkdownCell(e.Note)}
			if timed {
				row = slices.Insert(row, 1, MarkdownCell(e.Start), MarkdownCell(e.End))
			}
			rows = append(rows, row)
		}
		table(&b, header, rows, len(header)-3)
	}
	if len(r.Holidays) > 0 {
		b.WriteString("## Holidays\n\n")
		var rows [][]string
		for _, h := range r.Holidays {
			rows = append(rows, []string{h.Date.Format("Mon 2 Jan"), MarkdownCell(h.Name), holidayNote(h)})
		}
		table(&b, []string{"Day", "Name", "Kind"}, rows)
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func holidayNote(h storage.Holiday) string {
	kind := "Public"
	if h.Kind == work.HolidayOwn {
		kind = "Own"
	}
	switch h.Off {
	case 1:
		return kind
	case 0:
		return kind + ", normal work day"
	}
	return fmt.Sprintf("%s, %g%% free", kind, h.Off*100)
}

// writeDays lists the sessions, with a heading and a total for each week.
func (r *Report) writeDays(b *strings.Builder) {
	header := []string{"Day", "Start", "End", "Lunch", "Breaks", "Worked", "Note"}
	withProjects := len(r.ByProject()) > 0
	if withProjects {
		header = append(header, "Project")
	}
	worked := make(map[string]string)
	for _, week := range r.ByWeek() {
		worked[week.Label] = Hours(week.Worked)
	}
	for i := 0; i < len(r.Sessions); {
		label := r.weekLabel(r.Sessions[i].StartTime)
		var rows [][]string
		for ; i < len(r.Sessions) && r.weekLabel(r.Sessions[i].StartTime) == label; i++ {
			s := r.Sessions[i]
			end := s.EndTime.Format("15:04")
			if s.EndTime.Format("2006-01-02") != s.StartTime.Format("2006-01-02") {
				end += " next day"
			}
			lunch, breaks := r.TimeOff(s)
			row := []string{
				s.StartTime.Format("Mon 2 Jan"), s.StartTime.Format("15:04"), end,
				minutes(lunch), minutes(breaks), Hours(Worked(s)), MarkdownCell(r.noteFor(s)),
			}
			if withProjects {
				row = append(row, MarkdownCell(s.Project))
			}
			rows = append(rows, row)
		}
		sum := make([]string, len(header))
		sum[0], sum[5] = "**Total**", "**"+worked[label]+"**"
		rows = append(rows, sum)
		fmt.Fprintf(b, "### %s\n\n", label)
		table(b, header, rows, 1, 2, 3, 4, 5)
	}
}

func minutes(d time.Duration) string {
	if d == 0 {
		return "-"
	}
	return fmt.Sprintf("%d min", int(d.Minutes()))
}

func (r *Report) noteFor(s storage.WorkSession) string {
	mark := map[storage.SessionChange]string{
		storage.SessionAdded:  "(added later)",
		storage.SessionEdited: "(edited)",
	}[r.Changes[s.ID]]
	return strings.TrimSpace(s.Note + " " + mark)
}

func totalsTable(b *strings.Builder, name string, totals []Total) {
	var rows [][]string
	for _, t := range totals {
		rows = append(rows, []string{t.Label, fmt.Sprint(t.Days), Hours(t.Worked), Hours(t.Leave)})
	}
	table(b, []string{name, "Days worked", "Worked", "Leave"}, rows, 1, 2, 3)
}

// table pads the columns so that the file also reads well as plain text. The
// numeric columns are aligned right.
func table(b *strings.Builder, header []string, rows [][]string, numeric ...int) {
	right := make(map[int]bool)
	for _, column := range numeric {
		right[column] = true
	}
	widths := make([]int, len(header))
	for _, row := range append([][]string{header}, rows...) {
		for i, text := range row {
			widths[i] = max(widths[i], len([]rune(text)), 3)
		}
	}
	line := func(row []string) {
		for i, text := range row {
			pad := strings.Repeat(" ", widths[i]-len([]rune(text)))
			if right[i] {
				text = pad + text
			} else {
				text += pad
			}
			b.WriteString("| " + text + " ")
		}
		b.WriteString("|\n")
	}
	line(header)
	for i, width := range widths {
		if right[i] {
			b.WriteString("| " + strings.Repeat("-", width-1) + ": ")
		} else {
			b.WriteString("| " + strings.Repeat("-", width) + " ")
		}
	}
	b.WriteString("|\n")
	for _, row := range rows {
		line(row)
	}
	b.WriteString("\n")
}

// MarkdownCell keeps user text literal in exported tables and monthly archives.
func MarkdownCell(text string) string {
	return markdownEscapes.Replace(text)
}

var markdownEscapes = strings.NewReplacer(
	"\r\n", " ", "\r", " ", "\n", " ", "\\", "\\\\", "|", "\\|",
	"&", "&amp;", "<", "&lt;", ">", "&gt;", "[", "&#91;", "]", "&#93;",
	"!", "&#33;", "(", "&#40;", ")", "&#41;", "*", "&#42;", "_", "&#95;",
	"~", "&#126;", "\x60", "&#96;", "://", "&#58;//", "www.", "www&#46;",
)
