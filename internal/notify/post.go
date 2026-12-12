package notify

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/jobs"
	"github.com/workflowproj/workflow/internal/mail"
)

// Update is a notification about something that is not an issue, such as a software licence.
type Update struct {
	// Kind is one of Kinds; the person's choice for it decides how the update is emailed.
	Kind        string
	Title, Body string
	// Link is the path in the app the update leads to, e.g. /projects/KEY/licences?licence=….
	Link    string
	ActorID *uuid.UUID
	// Button labels the link in the email; Reason says why the person gets it.
	Button, Reason string
}

// LinkProject is the key of the project a notification's link is in ("" when it is not under
// /projects/KEY/). Senders use it to check the person can still see what the link leads to.
func LinkProject(link string) string {
	rest, ok := strings.CutPrefix(link, "/projects/")
	if !ok {
		return ""
	}
	key, _, _ := strings.Cut(rest, "/")
	key, _, _ = strings.Cut(key, "?")
	return key
}

// Post stores an in-app notification that is not about an issue and, in tx, sends it the way
// the person chose for its kind: an email right away, a line in their daily digest, or no
// email. Paused email, deactivated people and service accounts get the in-app notification
// only. The Slack app is told too; it decides from the person's Slack settings.
func (s *Service) Post(ctx context.Context, tx pgx.Tx, q *dbq.Queries, userID uuid.UUID, u Update) error {
	r, err := s.recipient(ctx, q, userID)
	if err != nil || r.user.ID == uuid.Nil {
		return err
	}
	delivery := Off
	if r.ok {
		delivery = r.settings.Delivery(u.Kind)
	}
	var stored *string
	if delivery == Digest {
		stored = &delivery
	}
	if err := q.CreateLinkNotification(ctx, dbq.CreateLinkNotificationParams{
		UserID: userID, Kind: u.Kind, Title: u.Title, Body: u.Body, Link: u.Link, ActorID: u.ActorID, EmailDelivery: stored,
	}); err != nil {
		return err
	}
	if delivery == Immediate {
		url := s.Cfg.PublicURL + u.Link
		e := Email{
			Brand:     s.Brand(),
			Subject:   u.Title,
			Preheader: Excerpt(strings.ReplaceAll(u.Body, "\n", " "), 120),
			Headline:  u.Title,
			Button:    &Link{Label: u.Button, URL: url},
			Reason:    u.Reason,
			ManageURL: s.ManageURL(),
		}
		if u.Body != "" {
			e.Intro = []string{Excerpt(u.Body, excerptLength)}
		}
		if u.Button == "" {
			e.Button.Label = "Open"
		}
		unsub := s.UnsubscribeURL(userID, "kinds:"+u.Kind)
		e.Unsub = &Link{Label: stopLabel([]string{u.Kind}), URL: unsub}
		msg, err := s.message(r.user.Email, e, unsub, "")
		if err != nil {
			return err
		}
		if err := mail.Queue(ctx, s.Jobs, tx, msg); err != nil {
			return err
		}
	}
	if s.Jobs != nil && s.Cfg.SlackApp() && r.user.Active && r.user.DeletedAt == nil {
		if _, err := s.Jobs.Insert(ctx, jobs.SlackNotify{UserID: userID, Link: u.Link, ActorID: u.ActorID, What: u.Kind, Title: u.Title, Body: u.Body}, nil); err != nil {
			return err
		}
	}
	return nil
}

// notices are the digest's updates that are not about an issue: those with a link, of kinds
// the person has not switched off since, in projects they can still browse.
func (s *Service) notices(ctx context.Context, q *dbq.Queries, r recipient, rows []pending) ([]pending, error) {
	var out []pending
	browsable := map[string]bool{}
	for _, n := range rows {
		if n.IssueID != nil || n.Link == "" || r.settings.Delivery(n.Kind) == Off {
			continue
		}
		if key := LinkProject(n.Link); key != "" {
			ok, seen := browsable[key]
			if !seen {
				if p, err := q.GetProjectByKey(ctx, key); err == nil {
					if ok, err = canBrowse(ctx, q, r.user, p); err != nil {
						return nil, err
					}
				}
				browsable[key] = ok
			}
			if !ok {
				continue
			}
		}
		out = append(out, n)
	}
	return out, nil
}
