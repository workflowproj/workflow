package authz

import (
	"slices"
	"testing"
)

func TestArchivedAccess(t *testing.T) {
	admin := NewAccess([]string{"admin"}, []string{string(ProjectBrowse), string(IssueEdit), string(ProjectAdmin)})
	if !admin.Has(IssueEdit) || !admin.Has(ProjectWrite) || admin.Archived() {
		t.Fatal("an active project grants what the roles give")
	}

	archived := admin
	archived.archived = true
	for _, p := range []Permission{IssueEdit, ProjectAdmin, ProjectWrite} {
		if archived.Has(p) {
			t.Errorf("archived: %s should be withheld", p)
		}
		if !archived.HasWhenActive(p) {
			t.Errorf("archived: HasWhenActive(%s) should answer as if active", p)
		}
	}
	if !archived.Has(ProjectBrowse) || !archived.CanBrowse() || !archived.Archived() {
		t.Error("archived: browsing remains")
	}
	if got := archived.List(); !slices.Equal(got, []string{string(ProjectBrowse)}) {
		t.Errorf("archived: List() = %v, want only browse", got)
	}

	// ProjectWrite still needs browse: it never grants more than the roles do.
	outsider := NewAccess(nil, nil)
	if outsider.Has(ProjectWrite) || outsider.HasWhenActive(ProjectWrite) {
		t.Error("no browse, no write")
	}
	// It's not a permission roles can be given.
	if IsKnown(string(ProjectWrite)) {
		t.Error("ProjectWrite must not be assignable to roles")
	}
}
