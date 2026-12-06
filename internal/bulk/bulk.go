// Package bulk applies one change (an edit, a transition or a delete) to many issues. The issues
// are fixed when the change is created, from keys or a query, and a background job works through
// them one at a time, each in its own transaction, as the person who asked: the same permission
// checks, validation, history and events as changing each issue by hand. Issues that can't be
// changed are skipped with the reason.
//
// The job saves its place after every issue and hands over to a continuation job after a time
// budget; a job whose seq is out of date stops, so only one execution works on an operation.
// Every action states a target (a value, a status, deleted), so an issue redone after a restart
// is simply already there.
package bulk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/db"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/jobs"
	"github.com/workflowproj/workflow/internal/tracker"
)

// MaxIssues is the most issues one bulk change can cover.
const MaxIssues = 1000

const (
	// stallAfter: a running operation without a checkpoint for this long is started again.
	stallAfter = 2 * time.Minute
	// maxRescues: an operation started again this many times fails instead.
	maxRescues = 3
	// keepFor: finished operations are deleted after this long.
	keepFor = 30 * 24 * time.Hour
	// via is recorded with the changes ("Ada via bulk change").
	via = "bulk change"
)

type Service struct {
	Pool    *pgxpool.Pool
	Q       *dbq.Queries
	Tracker *tracker.Service
	Jobs    jobs.Enqueuer
	Log     *slog.Logger
	Now     func() time.Time
	// Budget is how long one job execution works before a continuation job takes over.
	Budget time.Duration
	// Max is the most issues one bulk change can cover (MaxIssues).
	Max int
}

func New(pool *pgxpool.Pool, tr *tracker.Service, enq jobs.Enqueuer, log *slog.Logger) *Service {
	return &Service{Pool: pool, Q: dbq.New(pool), Tracker: tr, Jobs: enq, Log: log, Now: time.Now, Budget: time.Minute, Max: MaxIssues}
}

// Edit is what a bulk edit changes; fields left out stay as they are. Sprint and fix versions
// need issues of one project.
type Edit struct {
	Priority *string `json:"priority,omitempty"`
	// SetAssignee with a nil AssigneeID unassigns.
	SetAssignee bool       `json:"setAssignee,omitempty"`
	AssigneeID  *uuid.UUID `json:"assigneeId,omitempty"`
	// SetSprint with a nil SprintID moves the issues to the backlog.
	SetSprint bool       `json:"setSprint,omitempty"`
	SprintID  *uuid.UUID `json:"sprintId,omitempty"`
	// SetDueDate with a nil DueDate clears it.
	SetDueDate     bool        `json:"setDueDate,omitempty"`
	DueDate        *time.Time  `json:"dueDate,omitempty"`
	LabelsAdd      []string    `json:"labelsAdd,omitempty"`
	LabelsRemove   []string    `json:"labelsRemove,omitempty"`
	ReleasesAdd    []uuid.UUID `json:"releasesAdd,omitempty"`
	ReleasesRemove []uuid.UUID `json:"releasesRemove,omitempty"`
}

func (e Edit) empty() bool {
	return e.Priority == nil && !e.SetAssignee && !e.SetSprint && !e.SetDueDate && len(e.LabelsAdd) == 0 &&
		len(e.LabelsRemove) == 0 && len(e.ReleasesAdd) == 0 && len(e.ReleasesRemove) == 0
}

// Transition moves the issues into a status (by name: issues of different workflows share
// names), with an optional comment that also satisfies a transition screen asking for one.
type Transition struct {
	Status  string `json:"status"`
	Comment string `json:"comment,omitempty"`
}

// Input is a bulk change to create: the action and its parameters, and the issues by key or by
// query (one of the two).
type Input struct {
	Action     string
	IssueKeys  []string
	JQL        string
	Notify     bool
	Edit       *Edit
	Transition *Transition
}

type params struct {
	Edit       *Edit       `json:"edit,omitempty"`
	Transition *Transition `json:"transition,omitempty"`
}

// Problem is an issue left as it was, and why.
type Problem struct {
	Key     string `json:"key"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Problems decodes an operation's skipped issues.
func Problems(op dbq.BulkOperation) []Problem {
	out := []Problem{}
	_ = json.Unmarshal(op.Problems, &out)
	return out
}

// Params decodes an operation's edit or transition.
func Params(op dbq.BulkOperation) (*Edit, *Transition) {
	var p params
	_ = json.Unmarshal(op.Params, &p)
	return p.Edit, p.Transition
}

// ---------------------------------------------------------------------------
// Creating, reading and cancelling

// Create checks a bulk change and starts it. The issues must all be ones the person can see;
// turning notifications off needs admin of every project involved (or of the organisation).
func (s *Service) Create(ctx context.Context, actor *authz.Actor, in Input) (dbq.BulkOperation, error) {
	var none dbq.BulkOperation
	if actor.User == nil || actor.Type != authz.ActorUser {
		return none, apperr.Forbidden("only people can make bulk changes")
	}
	var p params
	switch in.Action {
	case "edit":
		if in.Edit == nil || in.Edit.empty() {
			return none, apperr.Invalid("edit", "choose at least one change")
		}
		if in.Edit.Priority != nil && !slices.Contains(tracker.Priorities(), *in.Edit.Priority) {
			return none, apperr.Invalid("edit.priority", "unknown priority %q", *in.Edit.Priority)
		}
		p.Edit = in.Edit
	case "transition":
		if in.Transition == nil || strings.TrimSpace(in.Transition.Status) == "" {
			return none, apperr.Invalid("transition.status", "choose a status")
		}
		t := *in.Transition
		t.Status, t.Comment = strings.TrimSpace(t.Status), strings.TrimSpace(t.Comment)
		p.Transition = &t
	case "delete":
	default:
		return none, apperr.Invalid("action", "action must be edit, transition or delete")
	}

	issues, err := s.issues(ctx, actor, in)
	if err != nil {
		return none, err
	}
	if err := s.parentsFirst(ctx, issues); err != nil {
		return none, err
	}
	projects, err := s.projectsOf(ctx, issues)
	if err != nil {
		return none, err
	}
	if e := p.Edit; e != nil {
		if err := s.checkPlanning(ctx, e, projects); err != nil {
			return none, err
		}
	}
	if !in.Notify && !actor.IsOrgAdmin() {
		for _, pr := range projects {
			access, err := s.Tracker.Authz.Access(ctx, actor, pr)
			if err != nil {
				return none, err
			}
			if !access.Has(authz.ProjectAdmin) {
				return none, apperr.Forbidden("only admins of %s can make changes without notifying anyone", pr.Key)
			}
		}
	}

	ids := make([]uuid.UUID, len(issues))
	for n, i := range issues {
		ids[n] = i.ID
	}
	raw, _ := json.Marshal(p)
	var jql *string
	if in.JQL != "" {
		jql = &in.JQL
	}
	var op dbq.BulkOperation
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx, q *dbq.Queries) error {
		op, err = q.CreateBulkOperation(ctx, dbq.CreateBulkOperationParams{
			ActorID: actor.User.ID, Action: in.Action, Params: raw, Notify: in.Notify, Jql: jql, IssueIds: ids, Total: int32(len(ids)),
		})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return apperr.Conflict("bulk_in_progress", "you already have a bulk change running; wait for it to finish or stop it")
			}
			return err
		}
		keys := make([]string, 0, 3)
		for _, i := range issues[:min(3, len(issues))] {
			keys = append(keys, i.key)
		}
		tracker.Audit(ctx, q, actor, "issue.bulk_change", "bulk_operation", op.ID.String(), nil, map[string]any{
			"action": in.Action, "issues": len(ids), "first": keys, "jql": in.JQL, "notify": in.Notify,
		})
		if s.Jobs == nil {
			return nil
		}
		_, err := s.Jobs.InsertTx(ctx, tx, jobs.BulkOperation{OperationID: op.ID, Seq: int(op.Seq)}, nil)
		return err
	})
	return op, err
}

type issueRef struct {
	ID        uuid.UUID
	ProjectID uuid.UUID
	TypeID    uuid.UUID
	key       string
}

// issues resolves the input's issues: every key must be an issue the person can browse; a query
// may match at most s.Max.
func (s *Service) issues(ctx context.Context, actor *authz.Actor, in Input) ([]issueRef, error) {
	switch {
	case len(in.IssueKeys) > 0 && in.JQL != "":
		return nil, apperr.Invalid("issueKeys", "give issue keys or a query, not both")
	case len(in.IssueKeys) > 0:
		if len(in.IssueKeys) > s.Max {
			return nil, apperr.Unprocessable("too_many", "a bulk change can cover at most %d issues", s.Max)
		}
		var out []issueRef
		var missing []string
		seen := map[uuid.UUID]bool{}
		for _, k := range in.IssueKeys {
			i, p, _, err := s.Tracker.IssueFor(ctx, actor, k, authz.ProjectBrowse)
			if err != nil {
				if apperr.IsNotFound(err) {
					missing = append(missing, k)
					continue
				}
				return nil, err
			}
			if !seen[i.ID] {
				seen[i.ID] = true
				out = append(out, issueRef{ID: i.ID, ProjectID: p.ID, TypeID: i.TypeID, key: tracker.IssueKey(p, i)})
			}
		}
		if len(missing) > 0 {
			return nil, apperr.Invalid("issueKeys", "no issue %s", strings.Join(missing, ", "))
		}
		return out, nil
	case in.JQL != "":
		ids, total, err := s.Tracker.SearchIDs(ctx, actor, in.JQL, s.Max+1, false) // archived projects can't change
		if err != nil {
			return nil, err
		}
		if total > s.Max {
			return nil, apperr.Unprocessable("too_many", "the query matches %d issues; a bulk change can cover at most %d", total, s.Max)
		}
		if len(ids) == 0 {
			return nil, apperr.Invalid("jql", "the query matches no issues")
		}
		rows, err := s.Q.GetIssuesByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		byID := map[uuid.UUID]dbq.Issue{}
		for _, i := range rows {
			byID[i.ID] = i
		}
		keys, err := s.keys(ctx, rows)
		if err != nil {
			return nil, err
		}
		out := make([]issueRef, 0, len(ids))
		for _, id := range ids {
			if i, ok := byID[id]; ok {
				out = append(out, issueRef{ID: i.ID, ProjectID: i.ProjectID, TypeID: i.TypeID, key: keys[i.ID]})
			}
		}
		return out, nil
	default:
		return nil, apperr.Invalid("issueKeys", "choose the issues to change")
	}
}

// parentsFirst orders the issues by hierarchy level, highest first (keeping the order within a
// level), so a parent is changed before its sub-tasks: moved into a sprint, the sub-tasks follow
// it rather than being refused for going on their own.
func (s *Service) parentsFirst(ctx context.Context, issues []issueRef) error {
	var typeIDs []uuid.UUID
	for _, i := range issues {
		if !slices.Contains(typeIDs, i.TypeID) {
			typeIDs = append(typeIDs, i.TypeID)
		}
	}
	types, err := s.Q.GetIssueTypesByIDs(ctx, typeIDs)
	if err != nil {
		return err
	}
	level := map[uuid.UUID]int32{}
	for _, t := range types {
		level[t.ID] = t.Level
	}
	slices.SortStableFunc(issues, func(a, b issueRef) int { return int(level[b.TypeID] - level[a.TypeID]) })
	return nil
}

func (s *Service) keys(ctx context.Context, issues []dbq.Issue) (map[uuid.UUID]string, error) {
	projects := map[uuid.UUID]dbq.Project{}
	out := map[uuid.UUID]string{}
	for _, i := range issues {
		p, ok := projects[i.ProjectID]
		if !ok {
			var err error
			if p, err = s.Q.GetProject(ctx, i.ProjectID); err != nil {
				return nil, err
			}
			projects[i.ProjectID] = p
		}
		out[i.ID] = tracker.IssueKey(p, i)
	}
	return out, nil
}

func (s *Service) projectsOf(ctx context.Context, issues []issueRef) ([]dbq.Project, error) {
	var out []dbq.Project
	seen := map[uuid.UUID]bool{}
	for _, i := range issues {
		if seen[i.ProjectID] {
			continue
		}
		seen[i.ProjectID] = true
		p, err := s.Q.GetProject(ctx, i.ProjectID)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// checkPlanning: a sprint or fix versions belong to one project, so the issues must all be in it.
func (s *Service) checkPlanning(ctx context.Context, e *Edit, projects []dbq.Project) error {
	planning := (e.SetSprint && e.SprintID != nil) || len(e.ReleasesAdd) > 0 || len(e.ReleasesRemove) > 0
	if !planning {
		return nil
	}
	if len(projects) != 1 {
		return apperr.Unprocessable("mixed_projects", "sprints and fix versions can only be changed for issues of one project")
	}
	p := projects[0]
	if e.SetSprint && e.SprintID != nil {
		sp, err := s.Q.GetSprint(ctx, *e.SprintID)
		if err != nil || sp.ProjectID != p.ID {
			return apperr.Invalid("edit.sprintId", "no such sprint in %s", p.Key)
		}
	}
	ids := append(slices.Clone(e.ReleasesAdd), e.ReleasesRemove...)
	if len(ids) > 0 {
		rels, err := s.Q.GetReleasesByIDs(ctx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if !slices.ContainsFunc(rels, func(r dbq.Release) bool { return r.ID == id && r.ProjectID == p.ID }) {
				return apperr.Invalid("edit.releases", "no such release in %s", p.Key)
			}
		}
	}
	return nil
}

// Get returns one of the person's own bulk changes.
func (s *Service) Get(ctx context.Context, actor *authz.Actor, id uuid.UUID) (dbq.BulkOperation, error) {
	op, err := s.Q.GetBulkOperation(ctx, id)
	if err != nil || actor.User == nil || op.ActorID != actor.User.ID {
		return dbq.BulkOperation{}, apperr.NotFound("bulk change")
	}
	return op, nil
}

// List returns the person's last ten bulk changes, newest first.
func (s *Service) List(ctx context.Context, actor *authz.Actor) ([]dbq.BulkOperation, error) {
	if actor.User == nil {
		return []dbq.BulkOperation{}, nil
	}
	return s.Q.ListBulkOperations(ctx, actor.User.ID)
}

// Cancel asks a running bulk change to stop after the issue in hand; the changes made so far stay.
func (s *Service) Cancel(ctx context.Context, actor *authz.Actor, id uuid.UUID) (dbq.BulkOperation, error) {
	op, err := s.Get(ctx, actor, id)
	if err != nil || op.Status != "running" {
		return op, err
	}
	out, err := s.Q.RequestBulkCancel(ctx, id)
	if db.IsNoRows(err) {
		return s.Q.GetBulkOperation(ctx, id) // finished meanwhile
	}
	return out, err
}

// ---------------------------------------------------------------------------
// Running

// Work applies an operation to its issues from where it got to, until it is done, cancelled or
// out of time (then a continuation job takes over).
func (s *Service) Work(ctx context.Context, args jobs.BulkOperation) error {
	op, err := s.Q.GetBulkOperation(ctx, args.OperationID)
	if err != nil {
		if db.IsNoRows(err) {
			return nil
		}
		return err
	}
	if op.Status != "running" || int(op.Seq) != args.Seq {
		return nil // finished, cancelled or taken over
	}
	actor, err := s.actorFor(ctx, op)
	if err != nil {
		return s.finish(ctx, op, "failed", err.Error())
	}
	edit, transition := Params(op)
	deadline := s.Now().Add(s.Budget)
	cancelled := op.CancelRequested
	for !cancelled && int(op.Cursor) < len(op.IssueIds) {
		id := op.IssueIds[op.Cursor]
		problem, err := s.apply(ctx, actor, op.Action, edit, transition, id)
		if err != nil {
			return err // shutting down: River retries from the last checkpoint
		}
		added := []Problem{}
		if problem != nil {
			op.Skipped++
			added = append(added, *problem)
		} else {
			op.Succeeded++
		}
		op.Cursor++
		raw, _ := json.Marshal(added)
		cancelled, err = s.Q.SaveBulkProgress(ctx, dbq.SaveBulkProgressParams{
			ID: op.ID, Seq: op.Seq, Cursor: op.Cursor, Succeeded: op.Succeeded, Skipped: op.Skipped, Problem: raw,
		})
		if err != nil {
			if db.IsNoRows(err) {
				return nil // another execution took over
			}
			return err
		}
		if int(op.Cursor) < len(op.IssueIds) && s.Now().After(deadline) {
			return s.handOver(ctx, op, false)
		}
	}
	if cancelled {
		return s.finish(ctx, op, "cancelled", "")
	}
	return s.finish(ctx, op, "done", "")
}

// actorFor is the person who made the change, as they are now (deactivated people's changes stop).
func (s *Service) actorFor(ctx context.Context, op dbq.BulkOperation) (*authz.Actor, error) {
	u, err := s.Q.GetUser(ctx, op.ActorID)
	if err != nil || !u.Active || u.DeletedAt != nil {
		return nil, errors.New("the person who started the change no longer has an active account")
	}
	role, err := s.Tracker.EffectiveOrgRole(ctx, u)
	if err != nil {
		return nil, err
	}
	a := authz.UserActor(u, role)
	a.Via = via
	a.Quiet = !op.Notify
	return a, nil
}

// apply changes one issue, returning why it was skipped (nil when it changed, or was already as
// asked). Only an error the run can't carry on from (shutting down) is returned as an error.
func (s *Service) apply(ctx context.Context, actor *authz.Actor, action string, edit *Edit, transition *Transition, id uuid.UUID) (*Problem, error) {
	var err error
	switch action {
	case "edit":
		_, _, err = s.Tracker.UpdateIssue(ctx, actor, id.String(), edit.patch())
	case "transition":
		_, err = s.Tracker.TransitionInto(ctx, actor, id, transition.Status, transition.Comment)
	case "delete":
		err = s.Tracker.DeleteIssue(ctx, actor, id.String())
		if apperr.IsNotFound(err) {
			if _, gone := s.Q.GetIssue(ctx, id); db.IsNoRows(gone) {
				return nil, nil // already gone (a sub-task of a parent deleted earlier)
			}
		}
	}
	if err == nil {
		return nil, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	p := &Problem{Key: s.keyOf(ctx, id), Code: "error", Message: "Something went wrong changing this issue."}
	if e, ok := apperr.As(err); ok {
		p.Code, p.Message = e.Code, sentence(e.Message)
		if apperr.IsNotFound(err) {
			p.Message = "The issue no longer exists or you can no longer see it."
		}
	} else {
		s.Log.Warn("bulk change: issue failed", "issue", id, "error", err)
	}
	return p, nil
}

func (e *Edit) patch() tracker.IssuePatch {
	p := tracker.IssuePatch{Priority: e.Priority, LabelsAdd: e.LabelsAdd, LabelsRemove: e.LabelsRemove, ReleaseIDsAdd: e.ReleasesAdd, ReleaseIDsRemove: e.ReleasesRemove}
	if e.SetAssignee {
		p.AssigneeID = tracker.Opt[uuid.UUID]{Set: true, Value: e.AssigneeID}
	}
	if e.SetSprint {
		p.SprintID = tracker.Opt[uuid.UUID]{Set: true, Value: e.SprintID}
	}
	if e.SetDueDate {
		p.DueDate = tracker.Opt[time.Time]{Set: true, Value: e.DueDate}
	}
	return p
}

func (s *Service) keyOf(ctx context.Context, id uuid.UUID) string {
	i, err := s.Q.GetIssue(ctx, id)
	if err != nil {
		return id.String()
	}
	p, err := s.Q.GetProject(ctx, i.ProjectID)
	if err != nil {
		return id.String()
	}
	return tracker.IssueKey(p, i)
}

// sentence capitalises a message and ends it with a full stop.
func sentence(m string) string {
	m = strings.TrimSpace(m)
	if m == "" {
		return m
	}
	m = strings.ToUpper(m[:1]) + m[1:]
	if !strings.HasSuffix(m, ".") && !strings.HasSuffix(m, "?") && !strings.HasSuffix(m, "!") {
		m += "."
	}
	return m
}

func (s *Service) finish(ctx context.Context, op dbq.BulkOperation, status, msg string) error {
	var e *string
	if msg != "" {
		e = &msg
	}
	return s.Q.FinishBulkOperation(ctx, dbq.FinishBulkOperationParams{ID: op.ID, Seq: op.Seq, Status: status, Error: e})
}

// handOver gives the operation to a new job execution (after a time budget, or a rescue).
func (s *Service) handOver(ctx context.Context, op dbq.BulkOperation, rescue bool) error {
	if s.Jobs == nil {
		return errors.New("no job queue to continue the bulk change")
	}
	r := int32(0)
	if rescue {
		r = 1
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx, q *dbq.Queries) error {
		seq, err := q.NextBulkSeq(ctx, dbq.NextBulkSeqParams{ID: op.ID, Seq: op.Seq, Rescue: r})
		if err != nil {
			if db.IsNoRows(err) {
				return nil // finished or taken over meanwhile
			}
			return err
		}
		_, err = s.Jobs.InsertTx(ctx, tx, jobs.BulkOperation{OperationID: op.ID, Seq: int(seq)}, nil)
		return err
	})
}

// Rescue starts again the operations whose job stopped without finishing (a worker restart),
// and fails those that keep stopping.
func (s *Service) Rescue(ctx context.Context) error {
	ops, err := s.Q.StalledBulkOperations(ctx, s.Now().Add(-stallAfter))
	if err != nil {
		return err
	}
	for _, op := range ops {
		if op.Rescues >= maxRescues {
			s.Log.Warn("bulk change stopped responding", "operation", op.ID, "issue", op.Cursor)
			if err := s.finish(ctx, op, "failed", fmt.Sprintf("The change stopped responding after %d of %d issues.", op.Cursor, op.Total)); err != nil {
				return err
			}
			continue
		}
		if err := s.handOver(ctx, op, true); err != nil {
			return err
		}
	}
	return nil
}

// Prune deletes finished operations after 30 days.
func (s *Service) Prune(ctx context.Context) error {
	_, err := s.Q.PruneBulkOperations(ctx, s.Now().Add(-keepFor))
	return err
}
