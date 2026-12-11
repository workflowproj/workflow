package httpapi

import (
	"context"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/workflowproj/workflow/internal/api"
	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/slackapp"
)

// ---------------------------------------------------------------------------
// The Slack app: installing it, and each person's direct messages

// slackBack returns the administrator to Administration → Slack with the outcome.
func slackBack(w http.ResponseWriter, r *http.Request, key, value string) {
	http.Redirect(w, r, slackapp.AdminPage+"?"+url.Values{key: {value}}.Encode(), http.StatusSeeOther)
}

func slackProblem(err error) string {
	if ae, ok := apperr.As(err); ok && ae.Status < 500 || ok && ae.Status == http.StatusBadGateway {
		return ae.Message
	}
	return "Something went wrong; try again."
}

// slackActor is who the browser is signed in as (nil for nobody). The install pages are outside
// /api, so the session is read here.
func (s *Server) slackActor(r *http.Request) *authz.Actor {
	a, err := s.Auth.Authenticate(r)
	if err != nil {
		return nil
	}
	return a
}

// slackInstall sends an administrator's browser to Slack's consent page ("Add to Slack").
func (s *Server) slackInstall(w http.ResponseWriter, r *http.Request) {
	to, err := s.Slack.AuthorizeURL(s.slackActor(r))
	if err != nil {
		slackBack(w, r, "error", slackProblem(err))
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther) // #nosec G710 -- to is Slack's consent page from the server's configuration; the request only contributes the signed state
}

// slackCallback is where Slack sends the administrator back, with a code to trade for the
// workspace's bot token.
func (s *Server) slackCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("error") != "" {
		// Slack's own error codes are short words (access_denied); never echo anything longer.
		msg := "Slack did not add the app."
		if q.Get("error") == "access_denied" {
			msg = "Adding the app was cancelled in Slack."
		}
		slackBack(w, r, "error", msg)
		return
	}
	ws, err := s.Slack.CompleteInstall(r.Context(), s.slackActor(r), q.Get("code"), q.Get("state"))
	if err != nil {
		if _, ok := apperr.As(err); !ok {
			s.Log.Error("slack install", "error", err)
		}
		slackBack(w, r, "error", slackProblem(err))
		return
	}
	slackBack(w, r, "connected", ws.TeamName)
}

func (s *Server) AdminGetSlackStatus(ctx context.Context, _ api.AdminGetSlackStatusRequestObject) (api.AdminGetSlackStatusResponseObject, error) {
	if _, err := orgAdmin(ctx); err != nil {
		return nil, err
	}
	rows, err := s.Slack.Workspaces(ctx)
	if err != nil {
		return nil, err
	}
	hooks := s.Cfg.HooksPublicURL
	out := api.SlackStatus{
		Configured: s.Cfg.SlackApp(), InstallUrl: slackapp.InstallPath, RedirectUrl: s.Slack.RedirectURL(),
		CommandUrl: hooks + slackapp.CommandPath, EventsUrl: hooks + slackapp.EventsPath, InteractivityUrl: hooks + slackapp.InteractivePath,
		Manifest: s.Slack.Manifest(), Workspaces: []api.SlackWorkspace{},
	}
	for _, w := range rows {
		v := api.SlackWorkspace{
			Id: w.ID, TeamId: w.TeamID, Name: w.TeamName, Domain: w.TeamDomain, InstalledAt: w.InstalledAt,
			Connected: w.RevokedAt == nil && w.BotTokenEnc != "", ChannelCount: int(w.ChannelCount),
		}
		if w.InstalledBy != nil {
			if u, err := s.Q.GetUser(ctx, *w.InstalledBy); err == nil {
				v.InstalledBy = &u.DisplayName
			}
		}
		out.Workspaces = append(out.Workspaces, v)
	}
	return api.AdminGetSlackStatus200JSONResponse(out), nil
}

func (s *Server) AdminDisconnectSlackWorkspace(ctx context.Context, req api.AdminDisconnectSlackWorkspaceRequestObject) (api.AdminDisconnectSlackWorkspaceResponseObject, error) {
	a, err := orgAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Slack.Disconnect(ctx, a, req.WorkspaceId); err != nil {
		return nil, err
	}
	return api.AdminDisconnectSlackWorkspace204Response{}, nil
}

// ListSlackChannels offers a project admin the channels the Slack app can post to.
func (s *Server) ListSlackChannels(ctx context.Context, req api.ListSlackChannelsRequestObject) (api.ListSlackChannelsResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	// The same people who manage the project's channels.
	if _, err := s.Automation.ListChatChannels(ctx, a, req.ProjectKey); err != nil {
		return nil, err
	}
	out := api.SlackChannelChoices{Channels: []api.SlackChannelChoice{}}
	workspaces, err := s.Slack.Connected(ctx)
	if err != nil {
		return nil, err
	}
	type workspace = struct {
		Id   uuid.UUID `json:"id"`
		Name string    `json:"name"`
	}
	out.Workspaces = []workspace{}
	for _, w := range workspaces {
		out.Workspaces = append(out.Workspaces, workspace{w.ID, w.TeamName})
	}
	if len(workspaces) == 0 {
		return api.ListSlackChannels200JSONResponse(out), nil
	}
	choices, err := s.Slack.Channels(ctx, deref(req.Params.Query))
	if err != nil {
		// The dialog still needs the workspaces; say why there are no channels.
		msg := slackProblem(err)
		out.Error = &msg
		return api.ListSlackChannels200JSONResponse(out), nil
	}
	for _, c := range choices {
		out.Channels = append(out.Channels, api.SlackChannelChoice{WorkspaceId: c.WorkspaceID, Workspace: c.WorkspaceName, Id: c.ID, Name: c.Name, Private: c.Private})
	}
	return api.ListSlackChannels200JSONResponse(out), nil
}

func (s *Server) slackSettingsView(ctx context.Context, kinds map[string]bool) (api.SlackNotificationSettings, error) {
	workspaces, err := s.Slack.Connected(ctx)
	if err != nil {
		return api.SlackNotificationSettings{}, err
	}
	out := api.SlackNotificationSettings{Available: s.Cfg.SlackApp() && len(workspaces) > 0, Preferences: []api.SlackNotificationPreference{}}
	for _, k := range slackapp.DMKinds() {
		out.Preferences = append(out.Preferences, api.SlackNotificationPreference{
			Kind: k.Key, Label: k.Label, Description: k.Description, Enabled: kinds[k.Key], Default: slackapp.DMDefault(k.Key),
		})
	}
	return out, nil
}

// slackUser is a signed-in member of the organisation: customers follow requests in the portal
// and service accounts are not in Slack.
func slackUser(ctx context.Context) (uuid.UUID, error) {
	a, err := actor(ctx)
	if err != nil {
		return uuid.UUID{}, err
	}
	if a.User == nil || a.IsCustomer() {
		return uuid.UUID{}, apperr.Forbidden("only members of the organisation have Slack notifications")
	}
	return a.User.ID, nil
}

func (s *Server) GetMySlackNotifications(ctx context.Context, _ api.GetMySlackNotificationsRequestObject) (api.GetMySlackNotificationsResponseObject, error) {
	id, err := slackUser(ctx)
	if err != nil {
		return nil, err
	}
	kinds, err := s.Slack.Kinds(ctx, id)
	if err != nil {
		return nil, err
	}
	out, err := s.slackSettingsView(ctx, kinds)
	if err != nil {
		return nil, err
	}
	return api.GetMySlackNotifications200JSONResponse(out), nil
}

func (s *Server) UpdateMySlackNotifications(ctx context.Context, req api.UpdateMySlackNotificationsRequestObject) (api.UpdateMySlackNotificationsResponseObject, error) {
	id, err := slackUser(ctx)
	if err != nil {
		return nil, err
	}
	change := map[string]bool{}
	for _, p := range req.Body.Preferences {
		change[p.Kind] = p.Enabled
	}
	kinds, err := s.Slack.SetKinds(ctx, id, change)
	if err != nil {
		return nil, err
	}
	out, err := s.slackSettingsView(ctx, kinds)
	if err != nil {
		return nil, err
	}
	return api.UpdateMySlackNotifications200JSONResponse(out), nil
}
