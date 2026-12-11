package slackapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/jobs"
	"github.com/workflowproj/workflow/internal/slackapi"
	"github.com/workflowproj/workflow/internal/tracker"
)

// read takes a request from Slack: the app must be configured and the signature valid.
func (s *Service) read(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if !s.Cfg.SlackApp() {
		http.NotFound(w, r)
		return nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		return nil, false
	}
	if !slackapi.Verify(r, body, s.Cfg.SlackSigningSecret, s.Now()) {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return nil, false
	}
	return body, true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// ---------------------------------------------------------------------------
// Events

// maxUnfurlLinks bounds the links previewed in one message.
const maxUnfurlLinks = 10

// HandleEvents receives Slack's Events API (POST /hooks/chat/slack/events): links shared in a
// channel, and the app being removed from a workspace.
func (s *Service) HandleEvents(w http.ResponseWriter, r *http.Request) {
	body, ok := s.read(w, r)
	if !ok {
		return
	}
	var ev struct {
		Type      string `json:"type"`
		Challenge string `json:"challenge"`
		TeamID    string `json:"team_id"`
		Event     struct {
			Type      string `json:"type"`
			Channel   string `json:"channel"`
			MessageTS string `json:"message_ts"`
			UnfurlID  string `json:"unfurl_id"`
			Source    string `json:"source"`
			Links     []struct {
				URL string `json:"url"`
			} `json:"links"`
			Tokens struct {
				Bot []string `json:"bot"`
			} `json:"tokens"`
		} `json:"event"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		http.Error(w, "bad JSON", http.StatusBadRequest)
		return
	}
	switch ev.Type {
	case "url_verification": // Slack checks the address when it is saved
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(ev.Challenge))
		return
	case "event_callback":
	default:
		w.WriteHeader(http.StatusOK)
		return
	}
	ctx := r.Context()
	switch ev.Event.Type {
	case "link_shared":
		var urls []string
		for _, l := range ev.Event.Links {
			if s.issueKeyOf(l.URL) != "" && len(urls) < maxUnfurlLinks {
				urls = append(urls, l.URL)
			}
		}
		if len(urls) == 0 {
			break
		}
		if _, err := s.Jobs.Insert(ctx, jobs.SlackUnfurl{
			TeamID: ev.TeamID, Channel: ev.Event.Channel, MessageTS: ev.Event.MessageTS,
			UnfurlID: ev.Event.UnfurlID, Source: ev.Event.Source, URLs: urls,
		}, nil); err != nil {
			s.Log.Warn("queue slack unfurl", "error", err)
			http.Error(w, "try again", http.StatusServiceUnavailable)
			return
		}
	case "app_uninstalled":
		s.workspaceGone(ctx, ev.TeamID, ev.Event.Type)
	case "tokens_revoked":
		if len(ev.Event.Tokens.Bot) > 0 {
			s.workspaceGone(ctx, ev.TeamID, ev.Event.Type)
		}
	}
	w.WriteHeader(http.StatusOK)
}

// issueKeyOf is the issue key in a link to an issue on this server ("" for any other link).
func (s *Service) issueKeyOf(raw string) string {
	rest, ok := strings.CutPrefix(raw, s.Cfg.PublicURL+"/browse/")
	if !ok {
		return ""
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	key, err := url.PathUnescape(rest)
	if err != nil || key == "" || len(key) > 64 {
		return ""
	}
	return strings.ToUpper(key)
}

// ---------------------------------------------------------------------------
// Shortcuts and the Create issue form

type interaction struct {
	Type        string `json:"type"`
	CallbackID  string `json:"callback_id"`
	TriggerID   string `json:"trigger_id"`
	ResponseURL string `json:"response_url"`
	Team        struct {
		ID     string `json:"id"`
		Domain string `json:"domain"`
	} `json:"team"`
	User struct {
		ID string `json:"id"`
	} `json:"user"`
	Channel struct {
		ID string `json:"id"`
	} `json:"channel"`
	Message struct {
		TS   string `json:"ts"`
		Text string `json:"text"`
	} `json:"message"`
	View struct {
		CallbackID      string `json:"callback_id"`
		PrivateMetadata string `json:"private_metadata"`
		State           struct {
			Values map[string]map[string]struct {
				Value          string `json:"value"`
				SelectedOption *struct {
					Value string `json:"value"`
				} `json:"selected_option"`
			} `json:"values"`
		} `json:"state"`
	} `json:"view"`
}

// value reads one field of a submitted form.
func (i *interaction) value(block string) string {
	v, ok := i.View.State.Values[block][actionValue]
	if !ok {
		return ""
	}
	if v.SelectedOption != nil {
		return v.SelectedOption.Value
	}
	return strings.TrimSpace(v.Value)
}

// maxMessageText is how much of a Slack message is carried into the description.
const maxMessageText = 1500

// HandleInteractive receives shortcuts and form submissions (POST /hooks/chat/slack/interactive).
func (s *Service) HandleInteractive(w http.ResponseWriter, r *http.Request) {
	body, ok := s.read(w, r)
	if !ok {
		return
	}
	form, err := url.ParseQuery(string(body))
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	var in interaction
	if err := json.Unmarshal([]byte(form.Get("payload")), &in); err != nil {
		http.Error(w, "bad payload", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	switch in.Type {
	case "shortcut", "message_action":
		if in.CallbackID != ShortcutCreate && in.CallbackID != ShortcutCreateMessage {
			break
		}
		job := jobs.SlackOpenForm{TeamID: in.Team.ID, SlackUserID: in.User.ID, TriggerID: in.TriggerID, ResponseURL: in.ResponseURL}
		if in.Type == "message_action" && in.Channel.ID != "" && in.Message.TS != "" {
			job.Message = &jobs.SlackMessage{Channel: in.Channel.ID, TS: in.Message.TS, Text: clip(in.Message.Text, maxMessageText), Link: messageLink(in.Team.Domain, in.Channel.ID, in.Message.TS)}
		}
		if _, err := s.Jobs.Insert(ctx, job, nil); err != nil {
			s.Log.Warn("queue slack create form", "error", err)
			http.Error(w, "try again", http.StatusServiceUnavailable)
			return
		}
	case "view_submission":
		if answer := s.submit(ctx, &in); answer != nil {
			writeJSON(w, answer)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

// messageLink is the address of a Slack message ("" without the workspace's domain).
func messageLink(domain, channel, ts string) string {
	if domain == "" {
		return ""
	}
	return "https://" + domain + ".slack.com/archives/" + channel + "/p" + strings.ReplaceAll(ts, ".", "")
}

func formErrors(block, msg string) map[string]any {
	return map[string]any{"response_action": "errors", "errors": map[string]string{block: msg}}
}

// submit handles a form: nil closes it, anything else is the answer Slack shows.
func (s *Service) submit(ctx context.Context, in *interaction) map[string]any {
	first := blockSummary
	if in.View.CallbackID == viewPickProject {
		first = blockProject
	} else if in.View.CallbackID != viewCreate {
		return nil
	}
	ws, err := s.Q.GetSlackWorkspaceByTeam(ctx, in.Team.ID)
	if err != nil || ws.RevokedAt != nil {
		return formErrors(first, "This Slack workspace is not connected to Workflow any more.")
	}
	u := s.knownMember(ctx, ws, in.User.ID)
	if u == nil {
		return formErrors(first, "Your Slack email address does not match an active Workflow account.")
	}
	actor, err := s.actor(ctx, *u)
	if err != nil {
		s.Log.Warn("slack form", "error", err)
		return formErrors(first, "Something went wrong; try again later.")
	}
	meta := decodeMeta(in.View.PrivateMetadata)
	if in.View.CallbackID == viewPickProject {
		p, types, err := s.creatable(ctx, actor, in.value(blockProject))
		if err != nil {
			return formErrors(blockProject, problem(err))
		}
		return map[string]any{"response_action": "update", "view": createView(p, types, meta)}
	}
	issue, _, err := s.Tracker.CreateIssue(ctx, actor, tracker.IssueInput{
		ProjectKey: meta.Project, TypeKey: in.value(blockType), Summary: in.value(blockSummary),
		Description: in.value(blockDescription), Priority: in.value(blockPriority),
	})
	if err != nil {
		return formErrors(errorBlock(err), problem(err))
	}
	if _, err := s.Jobs.Insert(ctx, jobs.SlackCreated{TeamID: ws.TeamID, SlackUserID: in.User.ID, IssueID: issue.ID, Message: meta.Message}, nil); err != nil {
		s.Log.Warn("queue slack confirmation", "error", err)
	}
	return nil
}

// creatable resolves a project the actor may create issues in, with the types the form offers.
func (s *Service) creatable(ctx context.Context, actor *authz.Actor, key string) (dbq.Project, []dbq.ListIssueTypesRow, error) {
	p, _, err := s.Tracker.ProjectFor(ctx, actor, key, authz.IssueCreate)
	if err != nil {
		return p, nil, err
	}
	all, err := s.Q.ListIssueTypes(ctx, p.ID)
	if err != nil {
		return p, nil, err
	}
	types := creatableTypes(all)
	if len(types) == 0 {
		return p, nil, apperr.Conflict("no_issue_types", "%s has no issue type that can be created here", p.Key)
	}
	return p, types, nil
}

// problem words an error for the person in Slack; anything unexpected stays vague.
func problem(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) && e.Status < 500 {
		return e.Message
	}
	return "Something went wrong; try again later."
}

// errorBlock is the form field an error belongs under.
func errorBlock(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) && len(e.Fields) > 0 {
		switch e.Fields[0].Field {
		case "typeKey", "type":
			return blockType
		case "description":
			return blockDescription
		case "priority":
			return blockPriority
		}
	}
	return blockSummary
}
