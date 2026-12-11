// Package slackapi is a small client for the parts of Slack's Web API the Slack app uses, and
// the check of Slack's request signature. It knows nothing about Workflow: callers pass the
// workspace's bot token.
package slackapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/workflowproj/workflow/internal/secure"
)

// Scopes the bot asks for when the app is installed.
var Scopes = []string{
	"chat:write", "chat:write.public", // post to channels, including public ones it has not joined
	"channels:read", "groups:read", // list channels to choose from
	"commands",                  // /wfm and the Create issue shortcuts
	"links:read", "links:write", // preview issue links
	"users:read", "users:read.email", // match Slack members to people here by email
	"im:write", // direct messages
}

// Client calls Slack's Web API.
type Client struct {
	HTTP    *http.Client
	BaseURL string // https://slack.com/api
}

// Error is Slack refusing a call: its error code ("channel_not_found"), or an HTTP status.
type Error struct {
	Method string
	Code   string
	Status int
	// RetryAfter is how long Slack asked to wait (rate limiting).
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("slack %s: %s", e.Method, e.Code)
	}
	return fmt.Sprintf("slack %s: HTTP %d", e.Method, e.Status)
}

// Temporary reports an error worth retrying: rate limiting or a failure on Slack's side.
func (e *Error) Temporary() bool {
	switch e.Code {
	case "ratelimited", "rate_limited", "internal_error", "fatal_error", "service_unavailable", "request_timeout":
		return true
	}
	return e.Code == "" && (e.Status == http.StatusTooManyRequests || e.Status >= 500)
}

// Code is the Slack error code of err, or "".
func Code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Temporary reports whether err is worth retrying. Network errors are.
func Temporary(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Temporary()
	}
	return err != nil
}

// Revoked reports that the workspace no longer accepts the token (the app was removed).
func Revoked(err error) bool {
	switch Code(err) {
	case "token_revoked", "invalid_auth", "account_inactive", "not_authed", "token_expired":
		return true
	}
	return false
}

func (c *Client) do(ctx context.Context, method string, req *http.Request, out any) error {
	req.Header.Set("User-Agent", "workflow-platform-slack/1.0")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("slack %s: %w", method, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("slack %s: %w", method, err)
	}
	var env struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if res.StatusCode != http.StatusOK || json.Unmarshal(raw, &env) != nil {
		e := &Error{Method: method, Status: res.StatusCode}
		if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s > 0 {
			e.RetryAfter = time.Duration(s) * time.Second
		}
		if res.StatusCode == http.StatusOK {
			e.Code = "invalid_response"
		}
		return e
	}
	if !env.OK {
		return &Error{Method: method, Code: env.Error, Status: res.StatusCode}
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// postJSON calls a method that takes a JSON body (the write methods).
func (c *Client) postJSON(ctx context.Context, token, method string, body, out any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/"+method, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", "Bearer "+token)
	return c.do(ctx, method, req, out)
}

// postForm calls a method that takes form fields (the read methods, and OAuth).
func (c *Client) postForm(ctx context.Context, token, method string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/"+method, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return c.do(ctx, method, req, out)
}

// Install is what Slack returns when the app is installed in a workspace.
type Install struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	Scope       string `json:"scope"`
	BotUserID   string `json:"bot_user_id"`
	AppID       string `json:"app_id"`
	Team        struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"team"`
}

// Exchange trades the code from "Add to Slack" for the workspace's bot token.
func (c *Client) Exchange(ctx context.Context, clientID, clientSecret, code, redirectURI string) (Install, error) {
	var out Install
	err := c.postForm(ctx, "", "oauth.v2.access", url.Values{
		"client_id": {clientID}, "client_secret": {clientSecret}, "code": {code}, "redirect_uri": {redirectURI},
	}, &out)
	if err == nil && (out.AccessToken == "" || out.Team.ID == "") {
		err = &Error{Method: "oauth.v2.access", Code: "no_bot_token"}
	}
	return out, err
}

// TeamDomain asks which workspace a token belongs to; the domain builds links to messages.
func (c *Client) TeamDomain(ctx context.Context, token string) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	if err := c.postForm(ctx, token, "auth.test", url.Values{}, &out); err != nil {
		return "", err
	}
	u, err := url.Parse(out.URL)
	if err != nil {
		return "", nil
	}
	return strings.TrimSuffix(u.Hostname(), ".slack.com"), nil
}

// Channel is a channel the bot can see.
type Channel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Private bool   `json:"is_private"`
}

// Channels lists public channels and the private ones the bot is in, up to max.
func (c *Client) Channels(ctx context.Context, token string, max int) ([]Channel, error) {
	var all []Channel
	cursor := ""
	for {
		var page struct {
			Channels []Channel `json:"channels"`
			Meta     struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		form := url.Values{"types": {"public_channel,private_channel"}, "exclude_archived": {"true"}, "limit": {"1000"}}
		if cursor != "" {
			form.Set("cursor", cursor)
		}
		if err := c.postForm(ctx, token, "conversations.list", form, &page); err != nil {
			return all, err
		}
		all = append(all, page.Channels...)
		cursor = page.Meta.NextCursor
		if cursor == "" || len(all) >= max {
			return all, nil
		}
	}
}

// PostMessage posts to a channel, or to a person when channel is their member ID; body holds
// "text" and "blocks". It returns the message's timestamp.
func (c *Client) PostMessage(ctx context.Context, token, channel string, body map[string]any) (string, error) {
	msg := map[string]any{"channel": channel}
	for k, v := range body {
		msg[k] = v
	}
	var out struct {
		TS string `json:"ts"`
	}
	err := c.postJSON(ctx, token, "chat.postMessage", msg, &out)
	return out.TS, err
}

// Unfurl attaches previews to the links in a message.
func (c *Client) Unfurl(ctx context.Context, token string, target map[string]any, unfurls map[string]any) error {
	body := map[string]any{"unfurls": unfurls}
	for k, v := range target {
		body[k] = v
	}
	return c.postJSON(ctx, token, "chat.unfurl", body, nil)
}

// OpenView opens a modal for the click that produced triggerID (valid for three seconds).
func (c *Client) OpenView(ctx context.Context, token, triggerID string, view map[string]any) error {
	return c.postJSON(ctx, token, "views.open", map[string]any{"trigger_id": triggerID, "view": view}, nil)
}

// UpdateView replaces an open modal.
func (c *Client) UpdateView(ctx context.Context, token, viewID string, view map[string]any) error {
	return c.postJSON(ctx, token, "views.update", map[string]any{"view_id": viewID, "view": view}, nil)
}

// Member is a person in a Slack workspace.
type Member struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
	IsBot   bool   `json:"is_bot"`
	Profile struct {
		Email string `json:"email"`
	} `json:"profile"`
}

// UserInfo looks a member up by ID.
func (c *Client) UserInfo(ctx context.Context, token, userID string) (Member, error) {
	var out struct {
		User Member `json:"user"`
	}
	err := c.postForm(ctx, token, "users.info", url.Values{"user": {userID}}, &out)
	return out.User, err
}

// UserByEmail finds the member with an email address; found is false when there is none.
func (c *Client) UserByEmail(ctx context.Context, token, email string) (m Member, found bool, err error) {
	var out struct {
		User Member `json:"user"`
	}
	err = c.postForm(ctx, token, "users.lookupByEmail", url.Values{"email": {email}}, &out)
	if Code(err) == "users_not_found" {
		return Member{}, false, nil
	}
	return out.User, err == nil, err
}

// Respond answers a slash command or shortcut through the response URL Slack gave with it.
func (c *Client) Respond(ctx context.Context, responseURL string, body map[string]any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, responseURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	if res.StatusCode >= 300 {
		return &Error{Method: "response_url", Status: res.StatusCode}
	}
	return nil
}

// Verify checks Slack's v0 request signature and rejects requests older than five minutes.
func Verify(r *http.Request, body []byte, secret string, now time.Time) bool {
	ts := r.Header.Get("X-Slack-Request-Timestamp")
	sec, err := strconv.ParseInt(ts, 10, 64)
	if secret == "" || err != nil || now.Sub(time.Unix(sec, 0)).Abs() > 5*time.Minute {
		return false
	}
	want := "v0=" + secure.HMACSHA256Hex(secret, []byte("v0:"+ts+":"+string(body)))
	return secure.Equal(r.Header.Get("X-Slack-Signature"), want)
}
