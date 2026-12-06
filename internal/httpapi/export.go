package httpapi

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/workflowproj/workflow/internal/api"
	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/csvexport"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/identity"
)

// exportChunk is how many issues are loaded at a time while writing an export.
const exportChunk = 500

// exportSearch writes the issues a query matches as CSV (GET /api/v1/search/export). The ids are
// found once up front, so a query matching too many fails before anything is sent; the issues
// are then loaded a chunk at a time. includeArchived=true searches archived projects too, as
// GET /search does (an archived project's own Issues tab).
func (s *Server) exportSearch(w http.ResponseWriter, r *http.Request) {
	a := identity.ActorFrom(r.Context())
	if a == nil {
		WriteProblem(s.Log, w, r, apperr.Unauthorized())
		return
	}
	if a.IsCustomer() {
		WriteProblem(s.Log, w, r, apperr.Forbidden("customers can't export issues"))
		return
	}
	ctx := r.Context()
	max := s.Cfg.ExportMaxRows
	q := r.URL.Query()
	includeArchived, _ := strconv.ParseBool(q.Get("includeArchived"))
	ids, total, err := s.Tracker.SearchIDs(ctx, a, q.Get("jql"), max+1, includeArchived)
	if err != nil {
		WriteProblem(s.Log, w, r, err)
		return
	}
	if total > max {
		WriteProblem(s.Log, w, r, apperr.Unprocessable("too_many", "the query matches %d issues; an export holds at most %d, so narrow the query", total, max))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="issues-%s.csv"`, s.Tracker.Now().UTC().Format("2006-01-02-1504")))
	w.Header().Set("Cache-Control", "no-store")
	out := csvexport.NewWriter(w)
	if err := out.Write(csvexport.Header); err != nil {
		return
	}
	for start := 0; start < len(ids); start += exportChunk {
		rows, err := s.exportRows(r, ids[start:min(start+exportChunk, len(ids))])
		if err != nil {
			// Headers are sent: end the file early, and say why in the log.
			s.Log.Warn("export failed", "error", err)
			return
		}
		for _, row := range rows {
			if err := out.Write(row); err != nil {
				return
			}
		}
	}
	if err := out.Flush(); err != nil {
		s.Log.Debug("export not delivered", "error", err)
	}
}

// exportRows loads one chunk of issues, in order, as CSV rows.
func (s *Server) exportRows(r *http.Request, ids []uuid.UUID) ([][]string, error) {
	ctx := r.Context()
	a := identity.ActorFrom(ctx)
	issues, err := s.Q.GetIssuesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	pos := make(map[uuid.UUID]int, len(ids))
	for n, id := range ids {
		pos[id] = n
	}
	slices.SortFunc(issues, func(x, y dbq.Issue) int { return pos[x.ID] - pos[y.ID] })
	views, err := s.Tracker.IssueViews(ctx, a, issues)
	if err != nil {
		return nil, err
	}
	var sprintIDs []uuid.UUID
	for _, i := range issues {
		if i.SprintID != nil && !slices.Contains(sprintIDs, *i.SprintID) {
			sprintIDs = append(sprintIDs, *i.SprintID)
		}
	}
	sprints := map[uuid.UUID]string{}
	if len(sprintIDs) > 0 {
		list, err := s.Q.GetSprintsByIDs(ctx, sprintIDs)
		if err != nil {
			return nil, err
		}
		for _, sp := range list {
			sprints[sp.ID] = sp.Name
		}
	}
	releases := map[uuid.UUID][]string{}
	rels, err := s.Q.ReleasesOfIssues(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, rel := range rels {
		releases[rel.IssueID] = append(releases[rel.IssueID], rel.Release.Name)
	}
	byID := make(map[uuid.UUID]dbq.Issue, len(issues))
	for _, i := range issues {
		byID[i.ID] = i
	}
	out := make([][]string, 0, len(views))
	for _, v := range views {
		i := byID[v.Id]
		row := csvexport.Issue{
			Key: v.Key, Project: v.ProjectKey, Type: v.Type.Name, Summary: v.Summary, Status: v.Status.Name,
			StatusCategory: categoryLabel(v.Status.Category), Priority: capitalise(string(v.Priority)), Labels: v.Labels,
			FixVersions: releases[i.ID], StoryPoints: v.StoryPoints, Created: v.CreatedAt, Updated: v.UpdatedAt, Resolved: v.ResolvedAt,
			StartDate: i.StartDate, DueDate: i.DueDate,
		}
		if v.Assignee != nil {
			row.Assignee = v.Assignee.DisplayName
		}
		if v.Reporter != nil {
			row.Reporter = v.Reporter.DisplayName
		}
		if i.SprintID != nil {
			row.Sprint = sprints[*i.SprintID]
		}
		if v.Parent != nil {
			row.Parent = v.Parent.Key
		}
		out = append(out, csvexport.IssueRow(row))
	}
	return out, nil
}

func categoryLabel(c api.StatusCategory) string {
	switch c {
	case api.StatusCategoryTodo:
		return "To Do"
	case api.StatusCategoryInProgress:
		return "In Progress"
	case api.StatusCategoryDone:
		return "Done"
	}
	return string(c)
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
