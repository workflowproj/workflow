package slackapp

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/db"
	"github.com/workflowproj/workflow/internal/db/dbq"
)

// How long a match between a Slack member and a person here is trusted before it is checked
// with Slack again: shorter when acting for someone than when looking for where to message them.
const (
	memberFresh  = time.Hour
	personFresh  = 7 * 24 * time.Hour
	missingFresh = 24 * time.Hour
)

// person is the active person a row points at, or nil. Service accounts and customers (who
// only use the customer portal) never act or get messages through Slack.
func (s *Service) person(ctx context.Context, id *uuid.UUID) *dbq.User {
	if id == nil {
		return nil
	}
	u, err := s.Q.GetUser(ctx, *id)
	if err != nil || !u.Active || u.DeletedAt != nil || u.Kind != "human" || u.OrgRole == authz.OrgCustomer {
		return nil
	}
	return &u
}

// remember replaces what is known about a Slack member and a person: either may be absent.
func (s *Service) remember(ctx context.Context, ws dbq.SlackWorkspace, slackUserID string, userID *uuid.UUID) error {
	return db.Tx(ctx, s.Pool, func(_ pgx.Tx, q *dbq.Queries) error {
		if err := q.DeleteSlackMember(ctx, dbq.DeleteSlackMemberParams{WorkspaceID: ws.ID, SlackUserID: slackUserID, UserID: userID}); err != nil {
			return err
		}
		return q.CreateSlackMember(ctx, dbq.CreateSlackMemberParams{WorkspaceID: ws.ID, SlackUserID: slackUserID, UserID: userID})
	})
}

// knownMember is the person a Slack member was matched to, from the database only: the hooks
// endpoints use it, after a worker made the match when it opened the form.
func (s *Service) knownMember(ctx context.Context, ws dbq.SlackWorkspace, slackUserID string) *dbq.User {
	row, err := s.Q.GetSlackMember(ctx, dbq.GetSlackMemberParams{WorkspaceID: ws.ID, SlackUserID: slackUserID})
	if err != nil {
		return nil
	}
	return s.person(ctx, row.UserID)
}

// member matches a Slack member to the active person with the same email address, asking
// Slack unless that was done recently. nil means nobody matches; email is the member's
// address when Slack was asked.
func (s *Service) member(ctx context.Context, ws dbq.SlackWorkspace, token, slackUserID string) (u *dbq.User, email string, err error) {
	row, err := s.Q.GetSlackMember(ctx, dbq.GetSlackMemberParams{WorkspaceID: ws.ID, SlackUserID: slackUserID})
	if err == nil && row.UserID != nil && s.Now().Sub(row.CheckedAt) < memberFresh {
		if u := s.person(ctx, row.UserID); u != nil {
			return u, u.Email, nil
		}
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, "", err
	}
	m, err := s.API.UserInfo(ctx, token, slackUserID)
	if err != nil {
		s.revokeIfGone(ctx, ws, err)
		return nil, "", err
	}
	var match *uuid.UUID
	if !m.Deleted && !m.IsBot && m.Profile.Email != "" {
		if found, err := s.Q.GetUserByEmail(ctx, m.Profile.Email); err == nil {
			if p := s.person(ctx, &found.ID); p != nil {
				u, match = p, &p.ID
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, "", err
		}
	}
	if err := s.remember(ctx, ws, slackUserID, match); err != nil {
		return nil, "", err
	}
	return u, m.Profile.Email, nil
}

// slackID finds a person in a workspace by their email address ("" when they are not in it).
func (s *Service) slackID(ctx context.Context, ws dbq.SlackWorkspace, token string, u dbq.User) (string, error) {
	row, err := s.Q.GetSlackPerson(ctx, dbq.GetSlackPersonParams{WorkspaceID: ws.ID, UserID: &u.ID})
	if err == nil {
		fresh := personFresh
		if row.SlackUserID == "" {
			fresh = missingFresh
		}
		if s.Now().Sub(row.CheckedAt) < fresh {
			return row.SlackUserID, nil
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	m, found, err := s.API.UserByEmail(ctx, token, u.Email)
	if err != nil {
		s.revokeIfGone(ctx, ws, err)
		return "", err
	}
	id := ""
	if found && !m.Deleted && !m.IsBot {
		id = m.ID
	}
	return id, s.remember(ctx, ws, id, &u.ID)
}

// forget drops a remembered match, so the next message looks the person up again.
func (s *Service) forget(ctx context.Context, ws dbq.SlackWorkspace, u dbq.User) {
	if err := s.Q.DeleteSlackMember(ctx, dbq.DeleteSlackMemberParams{WorkspaceID: ws.ID, UserID: &u.ID}); err != nil {
		s.Log.Warn("forget slack member", "error", err)
	}
}

// actor acts as a person from Slack: their own permissions, with changes marked "via Slack".
func (s *Service) actor(ctx context.Context, u dbq.User) (*authz.Actor, error) {
	role, err := s.Tracker.EffectiveOrgRole(ctx, u)
	if err != nil {
		return nil, err
	}
	a := authz.UserActor(u, role)
	a.Via = Via
	return a, nil
}

// canBrowse reports whether a person can see a project.
func (s *Service) canBrowse(ctx context.Context, u dbq.User, p dbq.Project) (bool, error) {
	a, err := s.actor(ctx, u)
	if err != nil {
		return false, err
	}
	access, err := s.Tracker.Authz.Access(ctx, a, p)
	return access.CanBrowse(), err
}
