package mention

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const (
	ada = "11111111-1111-4111-8111-111111111111"
	bob = "22222222-2222-4222-8222-222222222222"
	cat = "33333333-3333-4333-8333-333333333333"
)

func ids(us []uuid.UUID) string {
	var out []string
	for _, u := range us {
		out = append(out, u.String()[:2])
	}
	return strings.Join(out, ",")
}

func TestIDs(t *testing.T) {
	for _, tc := range []struct{ name, md, want string }{
		{"none", "Nothing to see", ""},
		{"one", "Thanks [@Ada Lovelace](mention:" + ada + ")!", "11"},
		{"in order, without repeats", "[@Bob](mention:" + bob + ") and [@Ada](mention:" + ada + "), again [@Bob](mention:" + bob + ")", "22,11"},
		{"upper-case id", "[@Ada](mention:" + strings.ToUpper(ada) + ")", "11"},
		{"in a list and a quote", "- [@Ada](mention:" + ada + ")\n> [@Bob](mention:" + bob + ")", "11,22"},
		{"code span", "Write `[@Ada](mention:" + ada + ")` to mention", ""},
		{"double-backtick span", "``a ` [@Ada](mention:" + ada + ")`` then [@Bob](mention:" + bob + ")", "22"},
		{"unclosed backtick is text", "a ` b [@Ada](mention:" + ada + ")", "11"},
		{"fenced block", "```\n[@Ada](mention:" + ada + ")\n```\n[@Bob](mention:" + bob + ")", "22"},
		{"tilde fence with info", "~~~md\n[@Ada](mention:" + ada + ")\n~~~\n", ""},
		{"unclosed fence hides the rest", "```\n[@Ada](mention:" + ada + ")", ""},
		{"a plain link isn't one", "[@Ada](https://example.com/" + ada + ")", ""},
		{"no @", "[Ada](mention:" + ada + ")", ""},
		{"bad id", "[@Ada](mention:not-a-uuid)", ""},
	} {
		if got := ids(IDs(tc.md)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestIDsCap(t *testing.T) {
	var b strings.Builder
	for i := 0; i < Max+10; i++ {
		fmt.Fprintf(&b, "[@P%d](mention:%s) ", i, uuid.NewString())
	}
	if n := len(IDs(b.String())); n != Max {
		t.Fatalf("got %d, want %d", n, Max)
	}
}

func TestNew(t *testing.T) {
	before := "[@Ada](mention:" + ada + ")"
	after := "[@Ada](mention:" + ada + ") and [@Cat](mention:" + cat + ")"
	if got := ids(New(before, after)); got != "33" {
		t.Fatalf("got %q, want only the new mention", got)
	}
	if got := New(after, after); len(got) != 0 {
		t.Fatalf("re-saving mentions nobody new: %v", got)
	}
}

func TestPlain(t *testing.T) {
	got := Plain("Thanks [@Ada Lovelace](mention:" + ada + "), see [docs](https://example.com)")
	if want := "Thanks @Ada Lovelace, see [docs](https://example.com)"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
