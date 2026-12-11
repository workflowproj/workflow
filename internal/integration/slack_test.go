package integration

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSlack stands in for Slack's Web API: it records every call and answers as Slack would.
type fakeSlack struct {
	*httptest.Server
	mu     sync.Mutex
	calls  []slackCall
	emails map[string]string // Slack user ID → email address
	fail   map[string]string // API method → Slack error code
}

type slackCall struct {
	Method string
	Token  string
	Body   obj        // JSON calls
	Form   url.Values // form calls
}

const slackBotToken = "xoxb-test-bot-token"

func newFakeSlack(t *testing.T) *fakeSlack {
	f := &fakeSlack{emails: map[string]string{}, fail: map[string]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		c := slackCall{Method: strings.TrimPrefix(r.URL.Path, "/"), Token: strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			_ = json.Unmarshal(raw, &c.Body)
		} else {
			c.Form, _ = url.ParseQuery(string(raw))
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, c)
		w.Header().Set("Content-Type", "application/json")
		answer := obj{"ok": true}
		if code := f.fail[c.Method]; code != "" {
			answer = obj{"ok": false, "error": code}
		} else {
			switch c.Method {
			case "oauth.v2.access":
				answer = obj{"ok": true, "access_token": slackBotToken, "token_type": "bot", "scope": "chat:write,commands",
					"bot_user_id": "UBOT", "app_id": "A1", "team": obj{"id": "T1", "name": "Acme"}}
			case "auth.test":
				answer["url"] = "https://acme.slack.com/"
			case "conversations.list":
				answer["channels"] = []obj{
					{"id": "C0BUGS", "name": "bugs", "is_private": false}, {"id": "C0TEAM", "name": "team-payments", "is_private": false},
					{"id": "G0SECRET", "name": "secret-bugs", "is_private": true},
				}
			case "users.info":
				email, ok := f.emails[c.Form.Get("user")]
				if !ok {
					answer = obj{"ok": false, "error": "user_not_found"}
					break
				}
				answer["user"] = obj{"id": c.Form.Get("user"), "profile": obj{"email": email}}
			case "users.lookupByEmail":
				answer = obj{"ok": false, "error": "users_not_found"}
				for id, email := range f.emails {
					if email == c.Form.Get("email") {
						answer = obj{"ok": true, "user": obj{"id": id, "profile": obj{"email": email}}}
					}
				}
			case "chat.postMessage":
				answer["ts"] = "1700000000.000100"
			}
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(f.Close)
	return f
}

// take returns the calls to one API method since the last take, and forgets all calls.
func (f *fakeSlack) take(method string) []slackCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []slackCall
	for _, c := range f.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	f.calls = nil
	return out
}

func (f *fakeSlack) set(method, code string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail[method] = code
}

const slackSecret = "slack-signing"

// slackPost sends a request to the hooks component the way Slack signs it.
func (e *Env) slackPost(path, contentType, body, secret string) Response {
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + stamp + ":" + body))
	c := e.anon()
	c.csrf = false
	return c.do("POST", path, body, "Content-Type", contentType,
		"X-Slack-Request-Timestamp", stamp, "X-Slack-Signature", "v0="+hex.EncodeToString(mac.Sum(nil)))
}

func (e *Env) slackEvent(ev obj) Response {
	raw, _ := json.Marshal(ev)
	return e.slackPost("/hooks/chat/slack/events", "application/json", string(raw), slackSecret)
}

func (e *Env) slackInteraction(payload obj) Response {
	raw, _ := json.Marshal(payload)
	return e.slackPost("/hooks/chat/slack/interactive", "application/x-www-form-urlencoded", url.Values{"payload": {string(raw)}}.Encode(), slackSecret)
}

func newSlackEnv(t *testing.T) (*Env, *fakeSlack) {
	slack := newFakeSlack(t)
	e := newEnv(t, withEnv("WFM_SLACK_SIGNING_SECRET", slackSecret), withEnv("WFM_SLACK_CLIENT_ID", "111.222"),
		withEnv("WFM_SLACK_CLIENT_SECRET", "client-secret"), withEnv("WFM_SLACK_API_URL", slack.URL))
	return e, slack
}

// connectSlack takes an administrator through Add to Slack.
func connectSlack(t *testing.T, admin *Client) {
	t.Helper()
	r := admin.do("GET", "/integrations/slack/install", nil)
	eq(t, r.Status, 303, "install redirects to Slack")
	to, err := url.Parse(r.Header.Get("Location"))
	if err != nil || to.Host != "slack.com" || to.Query().Get("client_id") != "111.222" || !strings.Contains(to.Query().Get("scope"), "chat:write") {
		t.Fatalf("authorize URL: %s", r.Header.Get("Location"))
	}
	r = admin.do("GET", "/integrations/slack/callback?code=abc&state="+url.QueryEscape(to.Query().Get("state")), nil)
	eq(t, r.Status, 303, "callback redirects back")
	eq(t, r.Header.Get("Location"), "/admin/slack?connected=Acme", "back on the admin page")
}

// formValues is the state of a submitted Create issue form.
func formValues(fields map[string]string) obj {
	values := obj{}
	for block, v := range fields {
		if block == "summary" || block == "description" {
			values[block] = obj{"v": obj{"type": "plain_text_input", "value": v}}
		} else {
			values[block] = obj{"v": obj{"type": "static_select", "selected_option": obj{"value": v}}}
		}
	}
	return obj{"values": values}
}

func TestSlackInstall(t *testing.T) {
	e, slack := newSlackEnv(t)
	admin := e.login("ada@example.com", "Ada")
	mel := e.login("mel@example.com", "Mel")
	admin.createProject("CHAT", "scrum")

	mel.must("GET", "/api/v1/admin/slack", nil, 403, nil)
	var st obj
	admin.get("/api/v1/admin/slack", &st)
	eq(t, st["configured"], any(true), "configured")
	eq(t, len(st["workspaces"].([]any)), 0, "no workspace yet")
	for _, want := range []string{e.Srv.URL + "/hooks/chat/slack/events", e.Srv.URL + "/hooks/chat/slack/interactive", e.Srv.URL + "/integrations/slack/callback", "users:read.email", "wfm_create_issue_from_message"} {
		if !strings.Contains(str(st, "manifest"), want) {
			t.Fatalf("manifest lacks %q:\n%s", want, str(st, "manifest"))
		}
	}

	// Only an organisation admin can add the app, and only with the state they started with.
	r := mel.do("GET", "/integrations/slack/install", nil)
	if eq(t, r.Status, 303, "refused install goes back"); !strings.HasPrefix(r.Header.Get("Location"), "/admin/slack?error=") {
		t.Fatalf("non-admin install: %s", r.Header.Get("Location"))
	}
	r = admin.do("GET", "/integrations/slack/install", nil)
	to, _ := url.Parse(r.Header.Get("Location"))
	state := url.QueryEscape(to.Query().Get("state"))
	for _, c := range []struct {
		who  *Client
		path string
	}{
		{mel, "/integrations/slack/callback?code=abc&state=" + state},
		{admin, "/integrations/slack/callback?code=abc&state=forged"},
		{admin, "/integrations/slack/callback?error=access_denied&state=" + state},
		{e.anon(), "/integrations/slack/callback?code=abc&state=" + state},
	} {
		r := c.who.do("GET", c.path, nil)
		if r.Status != 303 || !strings.HasPrefix(r.Header.Get("Location"), "/admin/slack?error=") {
			t.Fatalf("%s: %d %s", c.path, r.Status, r.Header.Get("Location"))
		}
	}
	eq(t, len(slack.take("oauth.v2.access")), 0, "no code was traded")

	// Slack refusing the code is reported, not stored.
	slack.set("oauth.v2.access", "invalid_code")
	r = admin.do("GET", "/integrations/slack/callback?code=abc&state="+state, nil)
	if !strings.Contains(r.Header.Get("Location"), "invalid_code") {
		t.Fatalf("refused code: %s", r.Header.Get("Location"))
	}
	slack.set("oauth.v2.access", "")
	slack.take("")

	connectSlack(t, admin)
	ex := slack.take("oauth.v2.access")
	eq(t, len(ex), 1, "code traded once")
	eq(t, ex[0].Form.Get("redirect_uri"), e.Srv.URL+"/integrations/slack/callback", "redirect URI")
	var sealed string
	if err := e.Pool.QueryRow(t.Context(), `SELECT bot_token_enc FROM slack_workspaces WHERE team_id = 'T1'`).Scan(&sealed); err != nil || sealed == "" || strings.Contains(sealed, slackBotToken) {
		t.Fatalf("bot token must be stored sealed: %q %v", sealed, err)
	}
	raw := admin.get("/api/v1/admin/slack", &st)
	if strings.Contains(string(raw.Body), slackBotToken) {
		t.Fatal("bot token returned by the API")
	}
	ws := st["workspaces"].([]any)[0].(obj)
	eq(t, str(ws, "name"), "Acme", "workspace name")
	eq(t, str(ws, "domain"), "acme", "workspace domain")
	eq(t, ws["connected"], any(true), "connected")
	eq(t, str(ws, "installedBy"), "Ada", "installed by")

	// Channels of the workspace, for project admins only.
	mel.must("GET", "/api/v1/projects/CHAT/chat-channels/slack-channels", nil, 403, nil)
	var choices obj
	admin.get("/api/v1/projects/CHAT/chat-channels/slack-channels?query=bug", &choices)
	var names []string
	for _, c := range choices["channels"].([]any) {
		names = append(names, str(c.(obj), "name"))
	}
	sameStrings(t, names, []string{"bugs", "secret-bugs"}, "channels matching the query, prefix first")
	eq(t, len(choices["workspaces"].([]any)), 1, "one connected workspace")
	slack.take("")
	admin.get("/api/v1/projects/CHAT/chat-channels/slack-channels?query=team", &choices)
	eq(t, len(slack.take("conversations.list")), 0, "channel list is cached briefly")

	// A channel the bot posts to.
	wsID := str(ws, "id")
	for _, bad := range []obj{
		{"provider": "slack", "name": "#bugs", "events": []string{"*"}},
		{"provider": "slack", "name": "#bugs", "slackWorkspaceId": wsID, "events": []string{"*"}},
		{"provider": "slack", "name": "#bugs", "slackWorkspaceId": wsID, "slackChannelId": "bugs", "events": []string{"*"}},
		{"provider": "slack", "name": "#bugs", "slackWorkspaceId": wsID, "slackChannelId": "C0BUGS", "webhookUrl": "https://hooks.slack.com/services/T/B/x", "events": []string{"*"}},
		{"provider": "mattermost", "name": "#bugs", "slackWorkspaceId": wsID, "slackChannelId": "C0BUGS", "events": []string{"*"}},
		{"provider": "slack", "name": "#bugs", "slackWorkspaceId": "00000000-0000-0000-0000-000000000000", "slackChannelId": "C0BUGS", "events": []string{"*"}},
	} {
		admin.must("POST", "/api/v1/projects/CHAT/chat-channels", bad, 400, nil)
	}
	var ch obj
	admin.must("POST", "/api/v1/projects/CHAT/chat-channels", obj{"provider": "slack", "name": "#bugs", "slackWorkspaceId": wsID, "slackChannelId": "C0BUGS", "events": []string{"issue.created"}}, 201, &ch)
	eq(t, str(ch, "delivery"), "slack_app", "delivery")
	eq(t, str(ch, "slackWorkspace"), "Acme", "workspace of the channel")
	eq(t, ch["connected"], any(true), "channel connected")

	admin.createIssue("CHAT", "bug", "Checkout crashes", nil)
	e.DrainJobs()
	posts := slack.take("chat.postMessage")
	eq(t, len(posts), 1, "one message posted by the bot")
	eq(t, posts[0].Token, slackBotToken, "bot token used")
	eq(t, str(posts[0].Body, "channel"), "C0BUGS", "posted to the chosen channel")
	eq(t, str(posts[0].Body, "text"), "Ada created a bug CHAT-1", "message text")

	// Slack refusing is recorded with what to do, and not retried.
	slack.set("chat.postMessage", "not_in_channel")
	admin.must("POST", "/api/v1/chat-channels/"+str(ch, "id")+"/test", nil, 202, nil)
	e.DrainJobs()
	var dels []obj
	admin.get("/api/v1/chat-channels/"+str(ch, "id")+"/deliveries", &dels)
	eq(t, str(dels[0], "status"), "failed", "refusal recorded")
	if !strings.Contains(str(dels[0], "lastError"), "/invite") {
		t.Fatalf("refusal should say what to do: %v", dels[0])
	}
	eq(t, str(dels[1], "status"), "delivered", "earlier delivery")
	eq(t, len(slack.take("chat.postMessage")), 1, "not retried")
	slack.set("chat.postMessage", "")

	// Moving the channel keeps the workspace.
	admin.must("PATCH", "/api/v1/chat-channels/"+str(ch, "id"), obj{"slackChannelId": "C0TEAM", "name": "#team-payments"}, 200, &ch)
	eq(t, str(ch, "slackChannelId"), "C0TEAM", "moved")

	// Requests that Slack did not sign are refused.
	raw2, _ := json.Marshal(obj{"type": "event_callback", "team_id": "T1", "event": obj{"type": "app_uninstalled"}})
	eq(t, e.slackPost("/hooks/chat/slack/events", "application/json", string(raw2), "wrong").Status, 401, "bad signature")
	eq(t, e.slackPost("/hooks/chat/slack/interactive", "application/x-www-form-urlencoded", "payload=%7B%7D", "wrong").Status, 401, "bad signature")
	r = e.slackEvent(obj{"type": "url_verification", "challenge": "c-123"})
	eq(t, string(r.Body), "c-123", "Slack's address check")

	// Removing the app in Slack disconnects the workspace; its channels say so.
	eq(t, e.slackEvent(obj{"type": "event_callback", "team_id": "T1", "event": obj{"type": "app_uninstalled"}}).Status, 200, "uninstall event")
	admin.get("/api/v1/admin/slack", &st)
	ws = st["workspaces"].([]any)[0].(obj)
	eq(t, ws["connected"], any(false), "disconnected by Slack")
	eq(t, ws["channelCount"], any(float64(1)), "channel kept")
	var chans []obj
	admin.get("/api/v1/projects/CHAT/chat-channels", &chans)
	eq(t, chans[0]["connected"], any(false), "channel shows its workspace is gone")
	admin.must("POST", "/api/v1/chat-channels/"+str(ch, "id")+"/test", nil, 202, nil)
	e.DrainJobs()
	admin.get("/api/v1/chat-channels/"+str(ch, "id")+"/deliveries", &dels)
	if !strings.Contains(str(dels[0], "lastError"), "disconnected") {
		t.Fatalf("delivery to a disconnected workspace: %v", dels[0])
	}
	eq(t, len(slack.take("chat.postMessage")), 0, "nothing sent without a token")
	admin.must("POST", "/api/v1/projects/CHAT/chat-channels", obj{"provider": "slack", "name": "#bugs", "slackWorkspaceId": wsID, "slackChannelId": "C0BUGS", "events": []string{"*"}}, 400, nil)

	// Adding it again reconnects the same workspace; disconnecting here keeps used workspaces.
	connectSlack(t, admin)
	admin.get("/api/v1/admin/slack", &st)
	eq(t, len(st["workspaces"].([]any)), 1, "same workspace")
	eq(t, st["workspaces"].([]any)[0].(obj)["connected"], any(true), "connected again")
	mel.must("DELETE", "/api/v1/admin/slack/workspaces/"+wsID, nil, 403, nil)
	admin.must("DELETE", "/api/v1/admin/slack/workspaces/"+wsID, nil, 204, nil)
	admin.get("/api/v1/admin/slack", &st)
	eq(t, st["workspaces"].([]any)[0].(obj)["connected"], any(false), "disconnected here")
	admin.must("DELETE", "/api/v1/chat-channels/"+str(ch, "id"), nil, 204, nil)
	admin.must("DELETE", "/api/v1/admin/slack/workspaces/"+wsID, nil, 204, nil)
	admin.get("/api/v1/admin/slack", &st)
	eq(t, len(st["workspaces"].([]any)), 0, "an unused workspace is forgotten")
}

func TestSlackNotConfigured(t *testing.T) {
	e := newEnv(t, withEnv("WFM_SLACK_SIGNING_SECRET", slackSecret))
	admin := e.login("ada@example.com", "Ada")
	var st obj
	admin.get("/api/v1/admin/slack", &st)
	eq(t, st["configured"], any(false), "not configured")
	r := admin.do("GET", "/integrations/slack/install", nil)
	if r.Status != 303 || !strings.HasPrefix(r.Header.Get("Location"), "/admin/slack?error=") {
		t.Fatalf("install without the app: %d %s", r.Status, r.Header.Get("Location"))
	}
	var prefs obj
	admin.get("/api/v1/me/slack-notifications", &prefs)
	eq(t, prefs["available"], any(false), "no direct messages without the app")
}

func TestSlackCreateIssue(t *testing.T) {
	e, slack := newSlackEnv(t)
	admin := e.login("ada@example.com", "Ada")
	admin.createProject("APP", "kanban")
	connectSlack(t, admin)
	slack.emails["UADA"], slack.emails["USTRANGER"] = "ada@example.com", "stranger@elsewhere.test"
	slack.take("")

	command := func(text, user string) Response {
		return e.slackPost("/hooks/chat/slack", "application/x-www-form-urlencoded", url.Values{
			"command": {"/wfm"}, "text": {text}, "team_id": {"T1"}, "user_id": {user}, "trigger_id": {"trig-1"},
			"response_url": {slack.URL + "/response"},
		}.Encode(), slackSecret)
	}
	submit := func(user, callback, meta string, fields map[string]string) Response {
		return e.slackInteraction(obj{"type": "view_submission", "team": obj{"id": "T1", "domain": "acme"}, "user": obj{"id": user},
			"view": obj{"callback_id": callback, "private_metadata": meta, "state": formValues(fields)}})
	}

	// Someone whose Slack email matches nobody is told so; no form opens.
	r := command("create APP", "USTRANGER")
	eq(t, r.Status, 200, "command accepted")
	eq(t, len(r.Body), 0, "nothing shown until the form opens")
	e.DrainJobs()
	eq(t, len(slack.take("views.open")), 0, "no form for a stranger")
	r = command("create APP", "USTRANGER")
	e.DrainJobs()
	said := slack.take("response")
	if len(said) != 1 || !strings.Contains(str(said[0].Body, "text"), "stranger@elsewhere.test") || str(said[0].Body, "response_type") != "ephemeral" {
		t.Fatalf("stranger should be told privately: %v", said)
	}
	eq(t, submit("USTRANGER", "wfm_create", `{"p":"APP"}`, map[string]string{"type": "task", "summary": "x"}).JSON()["response_action"], any("errors"), "a stranger cannot submit")

	// The form opens for a matched person, with the project's types.
	command("create app", "UADA")
	e.DrainJobs()
	opened := slack.take("views.open")
	eq(t, len(opened), 1, "form opened")
	eq(t, str(opened[0].Body, "trigger_id"), "trig-1", "trigger passed on")
	view := opened[0].Body["view"].(obj)
	eq(t, str(view, "callback_id"), "wfm_create", "create form")
	meta := str(view, "private_metadata")
	if rawView, _ := json.Marshal(view); !strings.Contains(string(rawView), `"Bug"`) || !strings.Contains(string(rawView), `"Task"`) {
		t.Fatalf("form should offer the issue types: %s", rawView)
	}

	// Field errors come back into the form.
	r = submit("UADA", "wfm_create", meta, map[string]string{"type": "task", "summary": "", "priority": "medium"})
	eq(t, r.JSON()["response_action"], any("errors"), "empty summary refused")
	eq(t, len(admin.search("project = APP")), 0, "nothing created")

	r = submit("UADA", "wfm_create", meta, map[string]string{"type": "bug", "summary": "Login fails on Safari", "description": "From Slack", "priority": "high"})
	eq(t, r.Status, 200, "submitted")
	eq(t, len(r.Body), 0, "an empty answer closes the form")
	issue := admin.issue("APP-1")
	eq(t, str(issue, "summary"), "Login fails on Safari", "summary")
	eq(t, str(issue, "priority"), "high", "priority")
	eq(t, str(issue, "reporter", "id"), admin.id(), "created as the matched person")
	var history []obj
	admin.get("/api/v1/issues/APP-1/history", &history)
	if len(history) == 0 || str(history[0], "via") != "Slack" {
		t.Fatalf("history should read \"via Slack\": %v", history)
	}
	e.DrainJobs()
	told := slack.take("chat.postMessage")
	if len(told) != 1 || str(told[0].Body, "channel") != "UADA" || !strings.Contains(str(told[0].Body, "text"), "/browse/APP-1|APP-1>") {
		t.Fatalf("confirmation: %v", told)
	}

	// Without a project the form asks for one first (Ada can create in two).
	admin.createProject("OPS", "kanban")
	command("create", "UADA")
	e.DrainJobs()
	opened = slack.take("views.open")
	eq(t, str(opened[0].Body["view"].(obj), "callback_id"), "wfm_pick_project", "project picker")
	r = submit("UADA", "wfm_pick_project", str(opened[0].Body["view"].(obj), "private_metadata"), map[string]string{"project": "OPS"})
	eq(t, r.JSON()["response_action"], any("update"), "the form moves on to the project's fields")
	eq(t, str(r.JSON()["view"].(obj), "callback_id"), "wfm_create", "create form for the chosen project")

	// From a message: the text is carried over and the confirmation goes to its thread.
	r = e.slackInteraction(obj{"type": "message_action", "callback_id": "wfm_create_issue_from_message", "trigger_id": "trig-2",
		"team": obj{"id": "T1", "domain": "acme"}, "user": obj{"id": "UADA"}, "channel": obj{"id": "C0BUGS"},
		"message": obj{"ts": "1700000001.000200", "text": "Payments page is blank"}, "response_url": slack.URL + "/response"})
	eq(t, r.Status, 200, "shortcut accepted")
	e.DrainJobs()
	opened = slack.take("views.open")
	eq(t, len(opened), 1, "form opened from the message")
	view = opened[0].Body["view"].(obj)
	r = submit("UADA", "wfm_pick_project", str(view, "private_metadata"), map[string]string{"project": "APP"})
	view = r.JSON()["view"].(obj)
	if rawView, _ := json.Marshal(view); !strings.Contains(string(rawView), "Payments page is blank") || !strings.Contains(string(rawView), "acme.slack.com/archives/C0BUGS/p1700000001000200") {
		t.Fatalf("description should carry the message and its link: %s", rawView)
	}
	submit("UADA", "wfm_create", str(view, "private_metadata"), map[string]string{"type": "task", "summary": "Blank payments page", "priority": "medium"})
	e.DrainJobs()
	told = slack.take("chat.postMessage")
	if len(told) != 1 || str(told[0].Body, "channel") != "C0BUGS" || str(told[0].Body, "thread_ts") != "1700000001.000200" {
		t.Fatalf("confirmation in the thread: %v", told)
	}

	// Archived projects and missing permissions refuse, as everywhere else.
	admin.must("POST", "/api/v1/projects/OPS/archive", nil, 200, nil)
	r = submit("UADA", "wfm_create", `{"p":"OPS"}`, map[string]string{"type": "task", "summary": "x", "priority": "medium"})
	eq(t, r.JSON()["response_action"], any("errors"), "archived project refuses")
	command("create OPS", "UADA")
	e.DrainJobs()
	eq(t, len(slack.take("views.open")), 0, "no form for an archived project")

	// Without the Slack app configured the command only reads.
	if !strings.Contains(str(command("help", "UADA").JSON(), "text"), "create") {
		t.Fatal("help should mention create")
	}
}

func TestSlackUnfurl(t *testing.T) {
	e, slack := newSlackEnv(t)
	admin := e.login("ada@example.com", "Ada")
	admin.createProject("APP", "kanban")
	admin.must("POST", "/api/v1/projects", obj{"key": "SEC", "name": "Secret", "template": "kanban", "access": "private"}, 201, nil)
	admin.createIssue("APP", "bug", "Login fails on Safari", obj{"priority": "high"})
	admin.createIssue("SEC", "task", "Acquisition plan", nil)
	connectSlack(t, admin)
	slack.take("")

	open, secret := e.Srv.URL+"/browse/APP-1", e.Srv.URL+"/browse/SEC-1"
	r := e.slackEvent(obj{"type": "event_callback", "team_id": "T1", "event": obj{"type": "link_shared", "channel": "C0BUGS", "message_ts": "1700000002.000300",
		"links": []obj{{"url": open}, {"url": secret}, {"url": e.Srv.URL + "/browse/APP-999"}, {"url": "https://example.com/browse/APP-1"}}}})
	eq(t, r.Status, 200, "event accepted")
	e.DrainJobs()
	calls := slack.take("chat.unfurl")
	eq(t, len(calls), 1, "one unfurl")
	eq(t, str(calls[0].Body, "channel"), "C0BUGS", "channel")
	eq(t, str(calls[0].Body, "ts"), "1700000002.000300", "message")
	unfurls := calls[0].Body["unfurls"].(obj)
	if len(unfurls) != 1 || unfurls[open] == nil {
		t.Fatalf("only the open project's issue is previewed: %v", unfurls)
	}
	rawCard, _ := json.Marshal(unfurls[open])
	for _, want := range []string{"Login fails on Safari", "Backlog", "High"} {
		if !strings.Contains(string(rawCard), want) {
			t.Fatalf("preview lacks %q: %s", want, rawCard)
		}
	}
	if strings.Contains(string(rawCard), "Acquisition") {
		t.Fatal("private issue leaked")
	}

	// Nothing to preview: Slack is not called at all.
	e.slackEvent(obj{"type": "event_callback", "team_id": "T1", "event": obj{"type": "link_shared", "channel": "C0BUGS", "message_ts": "1.2", "links": []obj{{"url": secret}}}})
	e.DrainJobs()
	eq(t, len(slack.take("chat.unfurl")), 0, "private links are left alone")
}

func TestSlackDirectMessages(t *testing.T) {
	e, slack := newSlackEnv(t)
	admin := e.login("ada@example.com", "Ada")
	mel := e.login("mel@example.com", "Mel")
	admin.createProject("APP", "kanban")
	connectSlack(t, admin)
	slack.emails["UADA"], slack.emails["UMEL"] = "ada@example.com", "mel@example.com"
	slack.take("")

	var prefs obj
	mel.get("/api/v1/me/slack-notifications", &prefs)
	eq(t, prefs["available"], any(true), "a workspace is connected")
	on := map[string]bool{}
	for _, p := range prefs["preferences"].([]any) {
		on[str(p.(obj), "kind")] = p.(obj)["enabled"].(bool)
	}
	if !on["assigned"] || !on["mentioned"] || on["watching"] {
		t.Fatalf("defaults: %v", on)
	}
	if _, portal := on["requests"]; portal {
		t.Fatal("portal kinds are not offered")
	}

	issue := admin.createIssue("APP", "task", "Upgrade Postgres", obj{"assigneeId": mel.id()})
	e.DrainJobs()
	dms := slack.take("chat.postMessage")
	eq(t, len(dms), 1, "Mel is told in Slack")
	eq(t, str(dms[0].Body, "channel"), "UMEL", "as a direct message")
	if raw, _ := json.Marshal(dms[0].Body); !strings.Contains(string(raw), "/browse/APP-1") || !strings.Contains(string(raw), "Ada") {
		t.Fatalf("message should link the issue and name who did it: %s", raw)
	}

	// The lookup is remembered; a kind that is off by default sends nothing.
	admin.must("POST", "/api/v1/issues/"+str(issue, "key")+"/comments", obj{"body": "Starting on Monday"}, 201, nil)
	e.DrainJobs()
	eq(t, len(slack.take("chat.postMessage")), 0, "comments on your issues are off by default")

	// Turning a kind off stops it; unknown kinds are refused.
	mel.must("PATCH", "/api/v1/me/slack-notifications", obj{"preferences": []obj{{"kind": "nonsense", "enabled": true}}}, 400, nil)
	mel.must("PATCH", "/api/v1/me/slack-notifications", obj{"preferences": []obj{{"kind": "assigned", "enabled": false}}}, 200, &prefs)
	admin.createIssue("APP", "task", "Rotate keys", obj{"assigneeId": mel.id()})
	e.DrainJobs()
	eq(t, len(slack.take("chat.postMessage")), 0, "assigned is off for Mel")
	mel.must("PATCH", "/api/v1/me/slack-notifications", obj{"preferences": []obj{{"kind": "assigned", "enabled": true}}}, 200, nil)

	// Someone who is not in the workspace gets nothing, and Slack is not asked every time.
	zed := e.login("zed@example.com", "Zed")
	admin.createIssue("APP", "task", "One", obj{"assigneeId": zed.id()})
	admin.createIssue("APP", "task", "Two", obj{"assigneeId": zed.id()})
	e.DrainJobs()
	eq(t, len(slack.take("users.lookupByEmail")), 1, "a miss is remembered for a while")
}
