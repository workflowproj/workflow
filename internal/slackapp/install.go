package slackapp

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/secure"
	"github.com/workflowproj/workflow/internal/slackapi"
	"github.com/workflowproj/workflow/internal/tracker"
)

// Paths of the install on the web component, and of what Slack calls on the hooks component.
const (
	InstallPath     = "/integrations/slack/install"
	CallbackPath    = "/integrations/slack/callback"
	CommandPath     = "/hooks/chat/slack"
	EventsPath      = "/hooks/chat/slack/events"
	InteractivePath = "/hooks/chat/slack/interactive"
	AdminPage       = "/admin/slack"
)

// Callback IDs of the shortcuts in the app's manifest.
const (
	ShortcutCreate        = "wfm_create_issue"
	ShortcutCreateMessage = "wfm_create_issue_from_message"
)

const stateTTL = 10 * time.Minute

// RedirectURL is where Slack sends the administrator back after "Add to Slack".
func (s *Service) RedirectURL() string { return s.Cfg.PublicURL + CallbackPath }

// AuthorizeURL starts an install for an administrator: Slack's consent page, with a signed
// state that names them and expires.
func (s *Service) AuthorizeURL(actor *authz.Actor) (string, error) {
	if !s.Cfg.SlackApp() {
		return "", apperr.Conflict("slack_not_configured", "the Slack app is not configured on this server")
	}
	if actor == nil || actor.User == nil || !actor.IsOrgAdmin() || actor.ViaToken() {
		return "", apperr.Forbidden("organisation admin role required")
	}
	state := s.Box.Sign(strings.Join([]string{"slack-install", actor.User.ID.String(), strconv.FormatInt(s.Now().Add(stateTTL).Unix(), 10), secure.Token("", 9)}, "|"))
	q := url.Values{
		"client_id": {s.Cfg.SlackClientID}, "scope": {strings.Join(slackapi.Scopes, ",")},
		"redirect_uri": {s.RedirectURL()}, "state": {state},
	}
	sep := "?"
	if strings.Contains(s.Cfg.SlackAuthorizeURL, "?") {
		sep = "&"
	}
	return s.Cfg.SlackAuthorizeURL + sep + q.Encode(), nil
}

func (s *Service) checkState(actor *authz.Actor, state string) error {
	bad := apperr.BadRequest("this Add to Slack link has expired or was started by someone else; start again from Administration → Slack")
	value, ok := s.Box.Verify(state)
	if !ok {
		return bad
	}
	parts := strings.Split(value, "|")
	if len(parts) != 4 || parts[0] != "slack-install" || parts[1] != actor.User.ID.String() {
		return bad
	}
	if exp, err := strconv.ParseInt(parts[2], 10, 64); err != nil || s.Now().Unix() > exp {
		return bad
	}
	return nil
}

// CompleteInstall finishes "Add to Slack": it checks the state, trades Slack's code for the
// workspace's bot token and stores the workspace (again, when it was connected before).
func (s *Service) CompleteInstall(ctx context.Context, actor *authz.Actor, code, state string) (dbq.SlackWorkspace, error) {
	if !s.Cfg.SlackApp() {
		return dbq.SlackWorkspace{}, apperr.Conflict("slack_not_configured", "the Slack app is not configured on this server")
	}
	if actor == nil || actor.User == nil || !actor.IsOrgAdmin() || actor.ViaToken() {
		return dbq.SlackWorkspace{}, apperr.Forbidden("organisation admin role required")
	}
	if err := s.checkState(actor, state); err != nil {
		return dbq.SlackWorkspace{}, err
	}
	if code == "" {
		return dbq.SlackWorkspace{}, apperr.BadRequest("Slack sent no authorisation code")
	}
	in, err := s.API.Exchange(ctx, s.Cfg.SlackClientID, s.Cfg.SlackClientSecret, code, s.RedirectURL())
	if err != nil {
		s.Log.Warn("slack install", "error", err)
		return dbq.SlackWorkspace{}, apperr.New(502, "slack_install_failed", "Slack did not complete the install (%s)", describe(err))
	}
	// The workspace's domain builds links to messages; the install works without it.
	domain, err := s.API.TeamDomain(ctx, in.AccessToken)
	if err != nil {
		s.Log.Warn("slack auth.test", "error", err)
	}
	ws, err := s.Q.UpsertSlackWorkspace(ctx, dbq.UpsertSlackWorkspaceParams{
		TeamID: in.Team.ID, TeamName: orDefault(in.Team.Name, in.Team.ID), TeamDomain: domain, AppID: in.AppID, BotUserID: in.BotUserID,
		BotTokenEnc: s.Box.Seal([]byte(in.AccessToken)), Scopes: in.Scope, InstalledBy: &actor.User.ID,
	})
	if err != nil {
		return ws, err
	}
	tracker.Audit(ctx, s.Q, actor, "slack.install", "slack_workspace", ws.ID.String(), nil, map[string]any{"team": ws.TeamName, "teamId": ws.TeamID})
	return ws, nil
}

func describe(err error) string {
	if c := slackapi.Code(err); c != "" {
		return c
	}
	return "Slack could not be reached"
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// Workspaces lists every workspace the app was installed in, connected or not.
func (s *Service) Workspaces(ctx context.Context) ([]dbq.ListSlackWorkspacesRow, error) {
	return s.Q.ListSlackWorkspaces(ctx)
}

// Connected lists the workspaces the bot can act in.
func (s *Service) Connected(ctx context.Context) ([]dbq.SlackWorkspace, error) {
	return s.Q.ListConnectedSlackWorkspaces(ctx)
}

// Disconnect forgets a workspace's bot token. Channels that post to it stay, and fail with a
// message saying so, until the workspace is connected again; with none, the workspace goes.
// The app itself is removed in Slack.
func (s *Service) Disconnect(ctx context.Context, actor *authz.Actor, id uuid.UUID) error {
	ws, err := s.Q.GetSlackWorkspace(ctx, id)
	if err != nil {
		return apperr.NotFound("Slack workspace")
	}
	rows, err := s.Q.ListSlackWorkspaces(ctx)
	if err != nil {
		return err
	}
	used := false
	for _, r := range rows {
		used = used || (r.ID == id && r.ChannelCount > 0)
	}
	if used {
		err = s.Q.RevokeSlackWorkspace(ctx, id)
	} else {
		err = s.Q.DeleteSlackWorkspace(ctx, id)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.channels, id)
	s.mu.Unlock()
	tracker.Audit(ctx, s.Q, actor, "slack.disconnect", "slack_workspace", id.String(), nil, map[string]any{"team": ws.TeamName, "teamId": ws.TeamID})
	return nil
}

// workspaceGone records that Slack reported the app removed from a workspace.
func (s *Service) workspaceGone(ctx context.Context, teamID, why string) {
	ws, err := s.Q.GetSlackWorkspaceByTeam(ctx, teamID)
	if err != nil || ws.RevokedAt != nil {
		return
	}
	if err := s.Q.RevokeSlackWorkspace(ctx, ws.ID); err != nil {
		s.Log.Warn("mark slack workspace revoked", "error", err)
		return
	}
	tracker.Audit(ctx, s.Q, authz.SystemActor(), "slack.uninstall", "slack_workspace", ws.ID.String(), nil, map[string]any{"team": ws.TeamName, "teamId": ws.TeamID, "event": why})
}

// Manifest is the Slack app to create at api.slack.com (Create New App → From a manifest),
// with this server's addresses filled in.
func (s *Service) Manifest() string {
	host := s.Cfg.PublicURL
	if u, err := url.Parse(s.Cfg.PublicURL); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	var scopes strings.Builder
	for _, sc := range slackapi.Scopes {
		fmt.Fprintf(&scopes, "      - %s\n", sc)
	}
	return fmt.Sprintf(`display_information:
  name: Workflow
  description: Issues from Workflow in Slack
features:
  bot_user:
    display_name: Workflow
    always_online: true
  slash_commands:
    - command: /wfm
      url: %[1]s
      description: Look up, search or create Workflow issues
      usage_hint: KEY-123 | search <query> | create [PROJECT]
      should_escape: false
  shortcuts:
    - name: Create issue
      type: global
      callback_id: %[4]s
      description: Create an issue in Workflow
    - name: Create issue
      type: message
      callback_id: %[5]s
      description: Create a Workflow issue from this message
  unfurl_domains:
    - %[6]s
oauth_config:
  redirect_urls:
    - %[7]s
  scopes:
    bot:
%[8]ssettings:
  event_subscriptions:
    request_url: %[2]s
    bot_events:
      - link_shared
      - app_uninstalled
      - tokens_revoked
  interactivity:
    is_enabled: true
    request_url: %[3]s
  org_deploy_enabled: false
  socket_mode_enabled: false
  token_rotation_enabled: false
`, s.Cfg.HooksPublicURL+CommandPath, s.Cfg.HooksPublicURL+EventsPath, s.Cfg.HooksPublicURL+InteractivePath,
		ShortcutCreate, ShortcutCreateMessage, host, s.RedirectURL(), scopes.String())
}
