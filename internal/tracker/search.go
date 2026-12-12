package tracker

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/search"
)

// jqlError converts a search error into a 400 carrying the character position.
func jqlError(err error) error {
	if se, ok := err.(*search.Error); ok {
		pos := se.Pos
		e := apperr.New(http.StatusBadRequest, "invalid_jql", "%s", se.Msg)
		e.Position = &pos
		return e
	}
	return err
}

// searchEnv describes the fields and calendars a query can use, read through q (the caller's
// transaction, when it has one, so a search inside it does not take a second connection).
func (s *Service) searchEnv(ctx context.Context, q *dbq.Queries, actor *authz.Actor) (search.Env, error) {
	defs, err := q.ListFieldDefinitions(ctx)
	if err != nil {
		return search.Env{}, err
	}
	env := search.Env{UserID: actor.UserID(), Now: s.Now(), Units: s.Units()}
	if s.SLACalendars != nil {
		env.SLACalendars = func() ([]search.SLACalendar, error) { return s.SLACalendars(ctx, q) }
	}
	// Issue keys in a query resolve only within projects the caller can browse, so a query can't
	// reveal what links to, or sits under, an issue it can't see.
	switch {
	case actor.Privileged() || actor.IsOrgAdmin():
	case actor.Type == authz.ActorPortal:
		var ids []uuid.UUID
		if actor.PortalProject != nil {
			ids = []uuid.UUID{*actor.PortalProject}
		}
		env.VisibleProjects = func() ([]uuid.UUID, error) { return ids, nil }
	default:
		// Archived projects count: their issues are still readable, and a key in one has to resolve
		// for the project's own issue list and for progress under an archived epic.
		env.VisibleProjects = func() ([]uuid.UUID, error) { return s.AllBrowsableProjectIDs(ctx, actor) }
	}
	for _, d := range defs {
		env.CustomFields = append(env.CustomFields, search.CustomField{Key: d.Key, Name: d.Name, Type: d.Type})
	}
	return env, nil
}

// SearchQuery is a compiled search with extra SQL constraints (used by boards).
type SearchQuery struct {
	JQL          string
	Extra        []string // additional SQL conditions over alias i, may use $n placeholders after Args
	ExtraArgs    []any
	DefaultOrder []search.Order
	Limit        int
	Offset       int
}

// Search runs JQL over the projects the actor can browse: the active ones, and with
// includeArchived the archived ones too (an archived project's own issue list).
func (s *Service) Search(ctx context.Context, actor *authz.Actor, jql string, limit, offset int, includeArchived bool) ([]dbq.Issue, int, error) {
	visible := s.BrowsableProjectIDs
	if includeArchived {
		visible = s.AllBrowsableProjectIDs
	}
	ids, err := visible(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	return s.runSearch(ctx, actor, ids, SearchQuery{
		JQL: jql, DefaultOrder: []search.Order{{Field: "created", Desc: true}}, Limit: limit, Offset: offset,
	})
}

// SearchIDs runs JQL over the projects the actor can browse and returns the matching issue ids
// in the query's order (newest first by default), at most limit of them, with the total count.
// Archived projects are searched only with includeArchived, as in Search.
func (s *Service) SearchIDs(ctx context.Context, actor *authz.Actor, jql string, limit int, includeArchived bool) ([]uuid.UUID, int, error) {
	visible := s.BrowsableProjectIDs
	if includeArchived {
		visible = s.AllBrowsableProjectIDs
	}
	projects, err := visible(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	return s.searchIDs(ctx, actor, projects, SearchQuery{JQL: jql, DefaultOrder: []search.Order{{Field: "created", Desc: true}}, Limit: limit})
}

// SearchIn runs JQL over the given projects (callers decide which projects are visible).
func (s *Service) SearchIn(ctx context.Context, actor *authz.Actor, projectIDs []uuid.UUID, jql string, limit int) ([]dbq.Issue, int, error) {
	return s.runSearch(ctx, actor, projectIDs, SearchQuery{JQL: jql, DefaultOrder: []search.Order{{Field: "updated", Desc: true}}, Limit: limit})
}

// SearchWith runs a search over the given projects (callers decide which are visible): queues.
func (s *Service) SearchWith(ctx context.Context, actor *authz.Actor, projectIDs []uuid.UUID, sq SearchQuery) ([]dbq.Issue, int, error) {
	return s.runSearch(ctx, actor, projectIDs, sq)
}

// MatchesTx reports whether an issue satisfies a JQL query, reading through tx: SLA goals are
// chosen inside the transaction that changes the request. currentUser() matches nobody.
func (s *Service) MatchesTx(ctx context.Context, tx pgx.Tx, projectID, issueID uuid.UUID, jql string) (bool, error) {
	where, _, args, err := s.compileWhere(ctx, dbq.New(tx), authz.SystemActor(), []uuid.UUID{projectID}, jql, []any{issueID}, nil)
	if err != nil {
		return false, err
	}
	var ok bool
	err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM issues i WHERE "+where+" AND i.id = $2::uuid)", args...).Scan(&ok)
	return ok, err
}

// IssueMatches reports whether an issue satisfies a JQL query (chat channel filters). It runs
// without a user, so currentUser() matches nobody.
func (s *Service) IssueMatches(ctx context.Context, projectID, issueID uuid.UUID, jql string) (bool, error) {
	issues, _, err := s.runSearch(ctx, authz.SystemActor(), []uuid.UUID{projectID}, SearchQuery{
		JQL: jql, Extra: []string{"i.id = $2::uuid"}, ExtraArgs: []any{issueID}, Limit: 1,
	})
	return len(issues) == 1, err
}

// ValidateJQL checks a query compiles (used when saving filters and boards).
func (s *Service) ValidateJQL(ctx context.Context, actor *authz.Actor, jql string) error {
	env, err := s.searchEnv(ctx, s.Q, actor)
	if err != nil {
		return err
	}
	_, err = search.CompileString(jql, env, 1, nil)
	return jqlError(err)
}

// compileWhere turns JQL into a SQL condition over issues aliased i, limited to projectIDs ($1);
// extraArgs take $2 onwards, ahead of the query's own arguments.
func (s *Service) compileWhere(ctx context.Context, q *dbq.Queries, actor *authz.Actor, projectIDs []uuid.UUID, jql string, extraArgs []any, order []search.Order) (where, orderBy string, args []any, err error) {
	env, err := s.searchEnv(ctx, q, actor)
	if err != nil {
		return "", "", nil, err
	}
	args = append([]any{projectIDs}, extraArgs...)
	compiled, err := search.CompileString(jql, env, len(args), order)
	if err != nil {
		return "", "", nil, jqlError(err)
	}
	where = "i.project_id = ANY($1::uuid[]) AND " + compiled.Where
	// Confidential requests the caller is not an agent of are in no result.
	if hidden, err := confidentialWhere(ctx, q, actor); err != nil {
		return "", "", nil, err
	} else if hidden != "" {
		where += " AND " + hidden
	}
	return where, compiled.OrderBy, append(args, compiled.Args...), nil
}

func (s *Service) runSearch(ctx context.Context, actor *authz.Actor, projectIDs []uuid.UUID, sq SearchQuery) ([]dbq.Issue, int, error) {
	if len(projectIDs) == 0 {
		return []dbq.Issue{}, 0, nil
	}
	ids, total, err := s.searchIDs(ctx, actor, projectIDs, sq)
	if err != nil {
		return nil, 0, err
	}
	issues, err := s.Q.GetIssuesByIDs(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	byID := make(map[uuid.UUID]dbq.Issue, len(issues))
	for _, i := range issues {
		byID[i.ID] = i
	}
	ordered := make([]dbq.Issue, 0, len(ids))
	for _, id := range ids {
		if i, ok := byID[id]; ok {
			ordered = append(ordered, i)
		}
	}
	return ordered, total, nil
}

// searchIDs is the ids page and total count of a search.
func (s *Service) searchIDs(ctx context.Context, actor *authz.Actor, projectIDs []uuid.UUID, sq SearchQuery) ([]uuid.UUID, int, error) {
	if len(projectIDs) == 0 {
		return []uuid.UUID{}, 0, nil
	}
	where, orderBy, args, err := s.compileWhere(ctx, s.Q, actor, projectIDs, sq.JQL, sq.ExtraArgs, sq.DefaultOrder)
	if err != nil {
		return nil, 0, err
	}
	for _, e := range sq.Extra {
		where += " AND " + e
	}
	if sq.Limit <= 0 {
		sq.Limit = 50
	}
	var total int
	if err := s.Pool.QueryRow(ctx, "SELECT count(*) FROM issues i WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("search count: %w", err)
	}
	rows, err := s.Pool.Query(ctx, fmt.Sprintf("SELECT i.id FROM issues i WHERE %s ORDER BY %s LIMIT %d OFFSET %d", where, orderBy, sq.Limit, sq.Offset), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("search: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return ids, total, err
}

// ---------------------------------------------------------------------------
// Saved filters

func (s *Service) CreateFilter(ctx context.Context, actor *authz.Actor, name, desc, jql string, shared bool) (dbq.SavedFilter, error) {
	if actor.User == nil {
		return dbq.SavedFilter{}, apperr.Forbidden("only people can save filters")
	}
	if err := s.ValidateJQL(ctx, actor, jql); err != nil {
		return dbq.SavedFilter{}, err
	}
	return s.Q.CreateFilter(ctx, dbq.CreateFilterParams{OwnerID: actor.User.ID, Name: name, Description: desc, Jql: jql, Shared: shared})
}

func (s *Service) UpdateFilter(ctx context.Context, actor *authz.Actor, id uuid.UUID, name, desc, jql string, shared bool) (dbq.SavedFilter, error) {
	f, err := s.Q.GetFilter(ctx, id)
	if err != nil || actor.User == nil || (f.OwnerID != actor.User.ID && !f.Shared) {
		return f, apperr.NotFound("filter")
	}
	if f.OwnerID != actor.User.ID && !actor.IsOrgAdmin() {
		return f, apperr.Forbidden("only the owner can change this filter")
	}
	if err := s.ValidateJQL(ctx, actor, jql); err != nil {
		return f, err
	}
	return s.Q.UpdateFilter(ctx, dbq.UpdateFilterParams{ID: id, Name: name, Description: desc, Jql: jql, Shared: shared})
}

func (s *Service) DeleteFilter(ctx context.Context, actor *authz.Actor, id uuid.UUID) error {
	f, err := s.Q.GetFilter(ctx, id)
	if err != nil || actor.User == nil || (f.OwnerID != actor.User.ID && !f.Shared) {
		return apperr.NotFound("filter")
	}
	if f.OwnerID != actor.User.ID && !actor.IsOrgAdmin() {
		return apperr.Forbidden("only the owner can delete this filter")
	}
	return s.Q.DeleteFilter(ctx, id)
}
