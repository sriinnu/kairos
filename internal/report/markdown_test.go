package report

import (
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/storage"
)

func TestLiteralMarkdownFields(t *testing.T) {
	start := time.Date(2026, 1, 6, 9, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	r := Report{
		From: start, To: end,
		Sessions: []storage.WorkSession{{Date: start, StartTime: start, EndTime: &end, Note: "![badge](image)", Project: "[team](page)"}},
		Leave:    []storage.LeaveEntry{{Date: start, Type: "<label>", Minutes: 10, Note: "[note](day)"}},
	}
	doc := r.Markdown()
	for _, want := range []string{"&#33;&#91;badge&#93;&#40;image&#41;", "&#91;team&#93;", "&lt;label&gt;", "&#91;note&#93;"} {
		if !strings.Contains(doc, want) {
			t.Errorf("missing literal %q", want)
		}
	}
	if strings.ContainsAny(doc, "[]<>") {
		t.Error("raw markup in report")
	}
}
