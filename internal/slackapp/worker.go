package slackapp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/chat"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/jobs"
	"github.com/workflowproj/workflow/internal/notify"
	"github.com/workflowproj/workflow/internal/slackapi"
)

// say tells one person something only they see: through the response URL of the command or
// shortcut they used, or else in a direct message.
func (s *Service) say(ctx context.Context, token, responseURL, slackUserID, text string) {
	var err error
	if responseURL != "" {
		err = s.API.Respond(ctx, responseURL, map[string]any{"response_type": "ephemeral", "text": text})
	} else {
		_, err = s.API.PostMessage(ctx, token, slackUserID, map[string]any{"text": text})
	}
	if err != nil {
		s.Log.Warn("slack reply", "error", err)
	}
}

// connected finds a workspace by Slack's team ID, with its token.
func (s *Service) connected(ctx context.Context, teamID string) (dbq.SlackWorkspace, string, bool) {
	ws, err := s.Q.GetSlackWorkspaceByTeam(ctx, teamID)
	if err != nil {
		return ws, "", false
	}
	token, ok := s.token(ws)
	return ws, token, ok
}

// OpenForm opens the Create issue form for the person who asked for it. Slack accepts the
// trigger for three seconds only, so anything that fails here is told to the person rather
// than retried.
func (s *Service) OpenForm(ctx context.Context, j jobs.SlackOpenForm) error {
	ws, token, ok := s.connected(ctx, j.TeamID)
	if !ok {
		return nil
	}
	u, email, err := s.member(ctx, ws, token, j.SlackUserID)
	if err != nil {
		s.Log.Warn("slack create form: who is asking", "error", err)
		s.say(ctx, token, j.ResponseURL, j.SlackUserID, "Something went wrong; try again later.")
		return nil
	}
	if u == nil {
		who := "Your Slack account"
		if email != "" {
			who = "Your Slack email address (" + email + ")"
		}
		s.say(ctx, token, j.ResponseURL, j.SlackUserID, who+" does not match an active Workflow account, so issues cannot be created for you from Slack.")
		return nil
	}
	actor, err := s.actor(ctx, *u)
	if err != nil {
		return err
	}
	meta := formMeta{Message: j.Message}
	var view map[string]any
	if j.ProjectKey != "" {
		p, types, err := s.creatable(ctx, actor, j.ProjectKey)
		if err != nil {
			s.say(ctx, token, j.ResponseURL, j.SlackUserID, "Cannot create an issue in "+j.ProjectKey+": "+problem(err))
			return nil
		}
		view = createView(p, types, meta)
	} else {
		all, err := s.Tracker.ListProjects(ctx, actor)
		if err != nil {
			return err
		}
		var projects []dbq.Project
		for _, p := range all {
			if p.Access.Has(authz.IssueCreate) {
				projects = append(projects, p.Project)
			}
		}
		switch len(projects) {
		case 0:
			s.say(ctx, token, j.ResponseURL, j.SlackUserID, "There is no project you can create issues in.")
			return nil
		case 1:
			p, types, err := s.creatable(ctx, actor, projects[0].Key)
			if err != nil {
				s.say(ctx, token, j.ResponseURL, j.SlackUserID, "Cannot create an issue in "+projects[0].Key+": "+problem(err))
				return nil
			}
			view = createView(p, types, meta)
		default:
			view = pickProjectView(projects, meta)
		}
	}
	if err := s.API.OpenView(ctx, token, j.TriggerID, view); err != nil {
		s.revokeIfGone(ctx, ws, err)
		s.Log.Warn("slack views.open", "error", err)
		msg := "Slack would not open the form (" + describe(err) + "). Try again."
		if c := slackapi.Code(err); c == "expired_trigger_id" || c == "trigger_expired" {
			msg = "That took too long and Slack gave up waiting. Try again."
		}
		s.say(ctx, token, j.ResponseURL, j.SlackUserID, msg)
	}
	return nil
}

// card describes an issue for a preview, if chat may show it to a whole channel.
func (s *Service) card(ctx context.Context, visible map[string]bool, names map[string]string, key string) (chat.Message, bool) {
	issue, err := s.Tracker.ResolveOpenIssue(ctx, s.Q, key)
	if err != nil {
		return chat.Message{}, false
	}
	view, err := s.Tracker.IssueView(ctx, nil, issue)
	if err != nil || !visible[issue.ProjectID.String()] {
		return chat.Message{}, false
	}
	assignee := ""
	if view.Assignee != nil {
		assignee = view.Assignee.DisplayName
	}
	return chat.IssueCard(view.Key, s.issueURL(view.Key), view.Summary, view.Status.Name, string(view.Status.Category),
		assignee, view.Type.Name, string(view.Priority), names[issue.ProjectID.String()]), true
}

// Unfurl previews the issue links in a Slack message. Everyone in the channel sees a preview,
// so only the projects the /wfm command may show are previewed; other links are left alone.
func (s *Service) Unfurl(ctx context.Context, j jobs.SlackUnfurl) error {
	ws, token, ok := s.connected(ctx, j.TeamID)
	if !ok {
		return nil
	}
	projects, err := s.Automation.CommandProjects(ctx)
	if err != nil {
		return err
	}
	visible, names := map[string]bool{}, map[string]string{}
	for id, p := range projects {
		visible[id.String()], names[id.String()] = true, p.Name
	}
	unfurls := map[string]any{}
	for _, u := range j.URLs {
		key := s.issueKeyOf(u)
		if key == "" {
			continue
		}
		if m, ok := s.card(ctx, visible, names, key); ok {
			unfurls[u] = map[string]any{"blocks": chat.Blocks(m)}
		}
	}
	if len(unfurls) == 0 {
		return nil
	}
	target := map[string]any{"channel": j.Channel, "ts": j.MessageTS}
	if j.UnfurlID != "" && j.Source != "" {
		target = map[string]any{"unfurl_id": j.UnfurlID, "source": j.Source}
	}
	err = s.API.Unfurl(ctx, token, target, unfurls)
	s.revokeIfGone(ctx, ws, err)
	if err != nil && !slackapi.Temporary(err) {
		s.Log.Warn("slack chat.unfurl", "error", err)
		return nil
	}
	return err
}

// Created tells the person who created an issue from Slack that it exists: in the thread of
// the message it came from when the bot can post there, otherwise in a direct message.
func (s *Service) Created(ctx context.Context, j jobs.SlackCreated) error {
	ws, token, ok := s.connected(ctx, j.TeamID)
	if !ok {
		return nil
	}
	issue, err := s.Q.GetIssue(ctx, j.IssueID)
	if err != nil {
		return nil // deleted since
	}
	view, err := s.Tracker.IssueView(ctx, nil, issue)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("<@%s> created <%s|%s> %s", j.SlackUserID, s.issueURL(view.Key), view.Key, escape(view.Summary))
	if j.Message != nil && j.Message.Channel != "" {
		_, err := s.API.PostMessage(ctx, token, j.Message.Channel, map[string]any{"text": text, "thread_ts": j.Message.TS, "unfurl_links": false})
		if err == nil {
			return nil
		}
		if slackapi.Temporary(err) {
			return err
		}
		// A channel the bot is not in: tell the person directly instead.
	}
	text = fmt.Sprintf("Created <%s|%s> %s", s.issueURL(view.Key), view.Key, escape(view.Summary))
	_, err = s.API.PostMessage(ctx, token, j.SlackUserID, map[string]any{"text": text, "unfurl_links": false})
	s.revokeIfGone(ctx, ws, err)
	if err != nil && !slackapi.Temporary(err) {
		s.Log.Warn("slack confirmation", "error", err)
		return nil
	}
	return err
}

// errNotYet retries a notification whose row is not committed yet.
var errNotYet = errors.New("notification not stored yet")

// Notify sends one notification to its recipient as a direct message, when they want that kind
// in Slack, can still see what it is about and are in a connected workspace.
func (s *Service) Notify(ctx context.Context, j jobs.SlackNotify) error {
	workspaces, err := s.Q.ListConnectedSlackWorkspaces(ctx)
	if err != nil || len(workspaces) == 0 {
		return err
	}
	u := s.person(ctx, &j.UserID)
	if u == nil {
		return nil
	}
	kinds, err := s.Kinds(ctx, u.ID)
	if err != nil {
		return err
	}
	if !kinds[j.What] {
		return nil
	}
	var m chat.Message
	if j.Link != "" {
		// Not about an issue (a licence): the link says where it leads and in which project.
		stored, err := s.Q.RecentLinkNotificationExists(ctx, dbq.RecentLinkNotificationExistsParams{UserID: u.ID, Link: j.Link, Kind: j.What, Title: j.Title})
		if err != nil {
			return err
		}
		if !stored {
			return errNotYet
		}
		m = chat.Message{Text: chat.Link(s.Cfg.PublicURL+j.Link, j.Title), Body: strings.TrimSpace(j.Body), Context: kindLabel(j.What)}
		if key := notify.LinkProject(j.Link); key != "" {
			p, err := s.Q.GetProjectByKey(ctx, key)
			if err != nil {
				return nil
			}
			if ok, err := s.canBrowse(ctx, *u, p); err != nil || !ok {
				return err
			}
			m.Context += " · " + p.Name
		}
	} else {
		issue, err := s.Q.GetIssue(ctx, j.IssueID)
		if err != nil {
			return nil // deleted since
		}
		// The notification is queued beside the change that caused it: if that change was rolled
		// back there is nothing to tell, and if it is not committed yet the job comes back.
		stored, err := s.Q.RecentNotificationExists(ctx, dbq.RecentNotificationExistsParams{UserID: u.ID, IssueID: &issue.ID, Kind: j.What, Title: j.Title})
		if err != nil {
			return err
		}
		if !stored {
			return errNotYet
		}
		p, err := s.Q.GetProject(ctx, issue.ProjectID)
		if err != nil {
			return nil
		}
		if ok, err := s.canBrowse(ctx, *u, p); err != nil || !ok {
			return err
		}
		view, err := s.Tracker.IssueView(ctx, nil, issue)
		if err != nil {
			return err
		}
		m = chat.Message{Text: chat.Link(s.issueURL(view.Key), j.Title), Body: strings.TrimSpace(j.Body), Context: kindLabel(j.What) + " · " + p.Name}
	}
	if j.ActorID != nil {
		if who, err := s.Q.GetUser(ctx, *j.ActorID); err == nil {
			m.Text = chat.Bold(who.DisplayName) + " · " + m.Text
		}
	}
	body := chat.Payload(chat.Slack, m)
	var last error
	for _, ws := range workspaces {
		token, ok := s.token(ws)
		if !ok {
			continue
		}
		id, err := s.slackID(ctx, ws, token, *u)
		if err != nil {
			last = err
			continue
		}
		if id == "" {
			continue
		}
		_, err = s.API.PostMessage(ctx, token, id, body)
		if err == nil {
			return nil
		}
		s.revokeIfGone(ctx, ws, err)
		if c := slackapi.Code(err); c == "channel_not_found" || c == "user_not_found" || c == "account_inactive" {
			s.forget(ctx, ws, *u) // they left this workspace: look them up again next time
			continue
		}
		last = err
	}
	if last != nil && !slackapi.Temporary(last) {
		s.Log.Warn("slack direct message", "error", last)
		return nil
	}
	return last
}
