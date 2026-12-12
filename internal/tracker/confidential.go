package tracker

import (
	"context"

	"github.com/google/uuid"

	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/db"
	"github.com/workflowproj/workflow/internal/db/dbq"
)

// Confidential requests
//
// A request of a confidential request type is read only by the agents named on the type; to
// everyone else who works in the project, administrators included, it does not exist. The
// people it belongs to (reporter, participants, approvers) follow it in the help centre as
// usual. The rule is enforced where issues are read:
//
//   - IssueFor, the loader of every single-issue path, answers "not found";
//   - compileWhere, the base of every search (boards, queues, reports, exports, bulk), leaves
//     them out;
//   - Notify, the one way notifications are made, only tells the type's agents;
//   - HiddenIssues filters the few listings that read issues by id (links, children, parents,
//     notifications, live events).
//
// What could show a request beside another issue is refused when it is written: a
// confidential request has no parent, children, links, sprint or releases, and cannot move
// to another project. Automation rules, webhooks, chat channels and Slack leave them alone.
//
// Automation, system and portal actors are not restricted: they act for the desk itself or
// for a person the help centre has already checked.

// confidentialKey passes a deleted request's confidential type to emit (never stored or sent).
const confidentialKey = "\x00confidentialType"

// restricted reports whether confidential requests are hidden from an actor at all.
func restricted(actor *authz.Actor) bool {
	return actor == nil || !(actor.Privileged() || actor.Type == authz.ActorPortal)
}

// ConfidentialType is the confidential request type of an issue, or nil.
func ConfidentialType(ctx context.Context, q *dbq.Queries, issueID uuid.UUID) (*uuid.UUID, error) {
	id, err := q.ConfidentialTypeOfIssue(ctx, issueID)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// IsConfidential reports whether an issue is a confidential request.
func IsConfidential(ctx context.Context, q *dbq.Queries, issueID uuid.UUID) (bool, error) {
	id, err := ConfidentialType(ctx, q, issueID)
	return id != nil, err
}

// MayRead reports whether an actor may read an issue as far as confidentiality goes (project
// access is checked separately).
func MayRead(ctx context.Context, q *dbq.Queries, actor *authz.Actor, issueID uuid.UUID) (bool, error) {
	if !restricted(actor) {
		return true, nil
	}
	rt, err := ConfidentialType(ctx, q, issueID)
	if err != nil || rt == nil {
		return err == nil, err
	}
	return userIsAgent(ctx, q, actor.UserID(), *rt)
}

func userIsAgent(ctx context.Context, q *dbq.Queries, userID *uuid.UUID, requestType uuid.UUID) (bool, error) {
	if userID == nil {
		return false, nil
	}
	return q.IsRequestTypeAgent(ctx, dbq.IsRequestTypeAgentParams{RequestTypeID: requestType, UserID: *userID})
}

// UserMayRead is MayRead for a person who is not the actor (someone to notify or assign).
func UserMayRead(ctx context.Context, q *dbq.Queries, userID, issueID uuid.UUID) (bool, error) {
	rt, err := ConfidentialType(ctx, q, issueID)
	if err != nil || rt == nil {
		return err == nil, err
	}
	return userIsAgent(ctx, q, &userID, *rt)
}

// hiddenTypes lists the confidential request types whose requests an actor does not see.
func hiddenTypes(ctx context.Context, q *dbq.Queries, actor *authz.Actor) ([]uuid.UUID, error) {
	if !restricted(actor) {
		return nil, nil
	}
	var uid *uuid.UUID
	if actor != nil {
		uid = actor.UserID()
	}
	return q.HiddenRequestTypes(ctx, uid)
}

// HiddenIssues returns which of the issues are confidential requests the actor does not see.
func HiddenIssues(ctx context.Context, q *dbq.Queries, actor *authz.Actor, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	types, err := hiddenTypes(ctx, q, actor)
	if err != nil || len(types) == 0 {
		return out, err
	}
	hidden, err := q.IssuesOfRequestTypes(ctx, dbq.IssuesOfRequestTypesParams{IssueIds: ids, RequestTypeIds: types})
	for _, id := range hidden {
		out[id] = true
	}
	return out, err
}

// HiddenIssues is HiddenIssues on the service's own connection.
func (s *Service) HiddenIssues(ctx context.Context, actor *authz.Actor, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	return HiddenIssues(ctx, s.Q, actor, ids)
}

// confidentialWhere is the SQL condition, over issues aliased i, that leaves out the
// confidential requests an actor does not see ("" when there are none). The ids are uuids
// read from the database, so they are written into the condition.
func confidentialWhere(ctx context.Context, q *dbq.Queries, actor *authz.Actor) (string, error) {
	types, err := hiddenTypes(ctx, q, actor)
	if err != nil || len(types) == 0 {
		return "", err
	}
	list := ""
	for i, id := range types {
		if i > 0 {
			list += ","
		}
		list += "'" + id.String() + "'"
	}
	return "NOT EXISTS (SELECT 1 FROM service_requests csr WHERE csr.issue_id = i.id AND csr.request_type_id IN (" + list + "))", nil
}

// errConfidential refuses what would show a confidential request beside another issue.
func errConfidential(what string) error {
	return apperr.Conflict("confidential_request", "a confidential request %s", what)
}

// notConfidential refuses an operation on a confidential request.
func notConfidential(ctx context.Context, q *dbq.Queries, issueID uuid.UUID, what string) error {
	ok, err := IsConfidential(ctx, q, issueID)
	if err != nil {
		return err
	}
	if ok {
		return errConfidential(what)
	}
	return nil
}

// ResolveOpenIssue is ResolveIssue for callers that act for no particular person (chat
// commands, link previews, commits): a confidential request is not found.
func (s *Service) ResolveOpenIssue(ctx context.Context, q *dbq.Queries, ref string) (dbq.Issue, error) {
	i, err := s.ResolveIssue(ctx, q, ref)
	if err != nil {
		return i, err
	}
	if ok, err := IsConfidential(ctx, q, i.ID); err != nil {
		return dbq.Issue{}, err
	} else if ok {
		return dbq.Issue{}, apperr.NotFound("issue")
	}
	return i, nil
}

// NotConfidentialSQL is a search condition (SearchQuery.Extra) that leaves confidential
// requests out of a search run for no particular person.
const NotConfidentialSQL = "NOT issue_is_confidential(i.id)"
