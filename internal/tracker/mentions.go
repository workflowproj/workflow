package tracker

import (
	"context"

	"github.com/google/uuid"

	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/mention"
	"github.com/workflowproj/workflow/internal/notify"
)

// notifyMentions sends a "mentioned" notification to the people after mentions who before didn't
// (an edit notifies only new mentions). It returns who was notified, so a comment's event can
// leave them out of the "commented" notification.
//
// A mention never grants access: only active people who can browse the project are notified,
// never the actor, customers or service accounts. In a service project only agents can browse,
// so internal notes reach agents only. Mentions written in the help centre notify nobody.
func (s *Service) notifyMentions(ctx context.Context, q *dbq.Queries, actor *authz.Actor, p dbq.Project, i dbq.Issue, before, after string) ([]uuid.UUID, error) {
	// A quiet bulk change notifies nobody, the people its comment mentions included.
	if actor.Type == authz.ActorPortal || actor.Quiet {
		return nil, nil
	}
	var to []uuid.UUID
	for _, id := range mention.New(before, after) {
		if uid := actor.UserID(); uid != nil && *uid == id {
			continue
		}
		u, err := q.GetUser(ctx, id)
		if err != nil || u.Kind != "human" {
			continue
		}
		ok, err := s.userCanBrowse(ctx, u, p)
		if err != nil {
			return nil, err
		}
		if ok {
			to = append(to, id)
		}
	}
	if len(to) == 0 {
		return nil, nil
	}
	body := notify.Excerpt(mention.Plain(after), 500)
	return to, s.Notify(ctx, q, to, actor.UserID(), &i.ID, "mentioned", issueKey(p, i)+": "+i.Summary, body)
}
