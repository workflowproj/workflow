package csvexport

import (
	"bytes"
	"testing"
	"time"
)

func TestCell(t *testing.T) {
	for in, want := range map[string]string{
		"":                    "",
		"Fix login":           "Fix login",
		"=1+1":                "'=1+1",
		"+44 20 7946 0000":    "'+44 20 7946 0000",
		"-2":                  "'-2",
		"@SUM(A1)":            "'@SUM(A1)",
		"\t=cmd":              "'\t=cmd",
		"\r=cmd":              "'\r=cmd",
		"a=1":                 "a=1",
		`=HYPERLINK("x","y")`: `'=HYPERLINK("x","y")`,
	} {
		if got := Cell(in); got != want {
			t.Errorf("Cell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWriter(t *testing.T) {
	var b bytes.Buffer
	w := NewWriter(&b)
	if err := w.Write([]string{"Key", "Summary"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Write([]string{"PLAT-1", "Say \"hi\", then =2+2\nnext line"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Write([]string{"PLAT-2", "=2+2"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	want := "\xEF\xBB\xBFKey,Summary\r\nPLAT-1,\"Say \"\"hi\"\", then =2+2\r\nnext line\"\r\nPLAT-2,'=2+2\r\n"
	if b.String() != want {
		t.Fatalf("got %q\nwant %q", b.String(), want)
	}
}

func TestIssueRow(t *testing.T) {
	pts := 2.5
	due := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	created := time.Date(2026, 1, 2, 10, 30, 0, 0, time.FixedZone("CET", 3600))
	row := IssueRow(Issue{
		Key: "PLAT-7", Project: "PLAT", Type: "Bug", Summary: "Crash", Status: "In Progress", StatusCategory: "In Progress",
		Priority: "High", Assignee: "Ada", Labels: []string{"ios", "crash"}, Sprint: "Sprint 4", FixVersions: []string{"1.0", "1.1"},
		StoryPoints: &pts, DueDate: &due, Created: created, Updated: created, Parent: "PLAT-1",
	})
	if len(row) != len(Header) {
		t.Fatalf("row has %d cells, header %d", len(row), len(Header))
	}
	want := []string{"PLAT-7", "PLAT", "Bug", "Crash", "In Progress", "In Progress", "High", "Ada", "", "ios; crash", "Sprint 4", "1.0; 1.1", "2.5", "", "2026-03-01", "2026-01-02T09:30:00Z", "2026-01-02T09:30:00Z", "", "PLAT-1"}
	for n := range want {
		if row[n] != want[n] {
			t.Errorf("%s = %q, want %q", Header[n], row[n], want[n])
		}
	}
}
