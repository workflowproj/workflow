// Package csvexport writes issues as CSV that spreadsheets open as is: UTF-8 with a byte order
// mark (Excel reads the file as UTF-8 only with one), CRLF line endings, lists joined with "; "
// and timestamps in RFC 3339 UTC. A cell a spreadsheet would run as a formula (starting =, +, -,
// @, a tab or a carriage return) is prefixed with an apostrophe, so it shows as text.
package csvexport

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"time"
)

// Header names the columns of IssueRow.
var Header = []string{
	"Key", "Project", "Type", "Summary", "Status", "Status category", "Priority", "Assignee", "Reporter", "Labels",
	"Sprint", "Fix versions", "Story points", "Start date", "Due date", "Created", "Updated", "Resolved", "Parent",
}

// Issue is one issue's values, as the export shows them.
type Issue struct {
	Key, Project, Type, Summary, Status, StatusCategory, Priority, Assignee, Reporter string
	Labels                                                                            []string
	Sprint                                                                            string
	FixVersions                                                                       []string
	StoryPoints                                                                       *float64
	StartDate, DueDate                                                                *time.Time
	Created, Updated                                                                  time.Time
	Resolved                                                                          *time.Time
	Parent                                                                            string
}

// IssueRow is an issue's cells, in Header's order.
func IssueRow(i Issue) []string {
	points := ""
	if i.StoryPoints != nil {
		points = strconv.FormatFloat(*i.StoryPoints, 'f', -1, 64)
	}
	return []string{
		i.Key, i.Project, i.Type, i.Summary, i.Status, i.StatusCategory, i.Priority, i.Assignee, i.Reporter, List(i.Labels),
		i.Sprint, List(i.FixVersions), points, Date(i.StartDate), Date(i.DueDate), Time(&i.Created), Time(&i.Updated), Time(i.Resolved), i.Parent,
	}
}

// Writer writes rows of cells.
type Writer struct {
	out     io.Writer
	csv     *csv.Writer
	started bool
}

func NewWriter(out io.Writer) *Writer {
	w := csv.NewWriter(out)
	w.UseCRLF = true
	return &Writer{out: out, csv: w}
}

// Write writes one row, guarding each cell; the first row is preceded by the byte order mark.
func (w *Writer) Write(cells []string) error {
	if !w.started {
		w.started = true
		if _, err := io.WriteString(w.out, "\xEF\xBB\xBF"); err != nil {
			return err
		}
	}
	row := make([]string, len(cells))
	for n, c := range cells {
		row[n] = Cell(c)
	}
	return w.csv.Write(row)
}

// Flush writes buffered rows and reports any write error.
func (w *Writer) Flush() error {
	w.csv.Flush()
	return w.csv.Error()
}

// Cell guards a value against running as a spreadsheet formula.
func Cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// List joins values with "; ".
func List(vals []string) string { return strings.Join(vals, "; ") }

// Time is a timestamp in RFC 3339 UTC, "" for none.
func Time(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// Date is a calendar date (YYYY-MM-DD), "" for none.
func Date(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}
