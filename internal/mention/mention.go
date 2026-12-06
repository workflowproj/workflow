// Package mention reads @mentions in Markdown. A mention is stored as a link with the mention
// scheme, [@Ada Lovelace](mention:<user id>), so it survives editing, search, the API and MCP,
// and a reader that doesn't know the format still sees "@Ada Lovelace".
package mention

import (
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// Max is how many people one text can mention; mentions after that are ignored.
const Max = 50

// pattern is one mention: the label (without brackets or line breaks) and the user id.
var pattern = regexp.MustCompile(`\[@([^\[\]\n]{1,200})\]\(mention:([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\)`)

// IDs lists the people mentioned in md, in order, without repeats, ignoring code spans and
// fenced code blocks (where the syntax is shown, not meant). At most Max.
func IDs(md string) []uuid.UUID {
	var out []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, m := range pattern.FindAllStringSubmatch(withoutCode(md), -1) {
		id, err := uuid.Parse(m[2])
		if err != nil || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) == Max {
			break
		}
	}
	return out
}

// New lists the people mentioned in after who weren't in before (an edit notifies only them).
func New(before, after string) []uuid.UUID {
	old := map[uuid.UUID]bool{}
	for _, id := range IDs(before) {
		old[id] = true
	}
	var out []uuid.UUID
	for _, id := range IDs(after) {
		if !old[id] {
			out = append(out, id)
		}
	}
	return out
}

// Plain replaces each mention with "@Label", for plain-text places: notification bodies, email
// excerpts and chat messages.
func Plain(md string) string {
	return pattern.ReplaceAllString(md, "@$1")
}

// withoutCode blanks out fenced code blocks and code spans, keeping everything else in place.
func withoutCode(md string) string {
	lines := strings.Split(md, "\n")
	fence := ""
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(strings.TrimSpace(trimmed), fence[:1]) == "" {
				fence = ""
			}
			lines[i] = ""
			continue
		}
		if len(line)-len(trimmed) <= 3 {
			if f := fenceOf(trimmed); f != "" {
				fence = f
				lines[i] = ""
				continue
			}
		}
		lines[i] = withoutSpans(line)
	}
	return strings.Join(lines, "\n")
}

// fenceOf is the opening fence of a fenced code block (``` or ~~~, three or more), if any.
func fenceOf(s string) string {
	for _, c := range []string{"`", "~"} {
		n := len(s) - len(strings.TrimLeft(s, c))
		if n >= 3 {
			return strings.Repeat(c, n)
		}
	}
	return ""
}

// withoutSpans blanks out `code spans`: a run of backticks up to the next run of the same length.
func withoutSpans(line string) string {
	var b strings.Builder
	for i := 0; i < len(line); {
		if line[i] != '`' {
			b.WriteByte(line[i])
			i++
			continue
		}
		n := 1
		for i+n < len(line) && line[i+n] == '`' {
			n++
		}
		closing := closingRun(line, i+n, n)
		if closing < 0 { // no closing run: the backticks are text
			b.WriteString(line[i : i+n])
			i += n
			continue
		}
		b.WriteString(strings.Repeat(" ", closing+n-i))
		i = closing + n
	}
	return b.String()
}

// closingRun finds the next run of exactly n backticks at or after from.
func closingRun(line string, from, n int) int {
	for j := from; j < len(line); {
		if line[j] != '`' {
			j++
			continue
		}
		k := j
		for k < len(line) && line[k] == '`' {
			k++
		}
		if k-j == n {
			return j
		}
		j = k
	}
	return -1
}
