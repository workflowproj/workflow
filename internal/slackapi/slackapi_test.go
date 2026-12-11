package slackapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestVerify(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	body := []byte("command=%2Fwfm&text=help")
	sign := func(secret string, at time.Time) *http.Request {
		ts := strconv.FormatInt(at.Unix(), 10)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte("v0:" + ts + ":" + string(body)))
		r := httptest.NewRequest(http.MethodPost, "/hooks/chat/slack", strings.NewReader(string(body)))
		r.Header.Set("X-Slack-Request-Timestamp", ts)
		r.Header.Set("X-Slack-Signature", "v0="+hex.EncodeToString(mac.Sum(nil)))
		return r
	}
	if !Verify(sign("s3cret", now), body, "s3cret", now) {
		t.Fatal("a correctly signed request must verify")
	}
	for name, r := range map[string]*http.Request{
		"wrong secret":    sign("other", now),
		"too old":         sign("s3cret", now.Add(-6*time.Minute)),
		"from the future": sign("s3cret", now.Add(6*time.Minute)),
		"unsigned":        httptest.NewRequest(http.MethodPost, "/", nil),
	} {
		if Verify(r, body, "s3cret", now) {
			t.Errorf("%s: must not verify", name)
		}
	}
	if Verify(sign("s3cret", now), []byte("command=%2Fwfm&text=other"), "s3cret", now) {
		t.Error("a changed body must not verify")
	}
	if Verify(sign("", now), body, "", now) {
		t.Error("no signing secret configured: nothing verifies")
	}
}

func TestErrors(t *testing.T) {
	answer := ""
	status := http.StatusOK
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(context.Background())
		if status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "7")
		}
		w.WriteHeader(status)
		fmt.Fprint(w, answer)
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	ctx := context.Background()

	answer = `{"ok":true,"ts":"1.2"}`
	ts, err := c.PostMessage(ctx, "xoxb-1", "C1", map[string]any{"text": "hi"})
	if err != nil || ts != "1.2" {
		t.Fatalf("post: %q %v", ts, err)
	}
	if got.Header.Get("Authorization") != "Bearer xoxb-1" || got.URL.Path != "/chat.postMessage" || !strings.HasPrefix(got.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("request: %s %v", got.URL.Path, got.Header)
	}

	// Slack refuses with HTTP 200 and a code.
	answer = `{"ok":false,"error":"not_in_channel"}`
	_, err = c.PostMessage(ctx, "xoxb-1", "C1", map[string]any{"text": "hi"})
	if Code(err) != "not_in_channel" || Temporary(err) || Revoked(err) {
		t.Fatalf("refusal: %v", err)
	}
	answer = `{"ok":false,"error":"token_revoked"}`
	if _, err = c.PostMessage(ctx, "xoxb-1", "C1", nil); !Revoked(err) || Temporary(err) {
		t.Fatalf("revoked token: %v", err)
	}
	answer = `{"ok":false,"error":"users_not_found"}`
	if _, found, err := c.UserByEmail(ctx, "xoxb-1", "nobody@example.com"); found || err != nil {
		t.Fatalf("an unknown email is not an error: %v %v", found, err)
	}

	// Rate limiting and failures on Slack's side are worth retrying.
	status, answer = http.StatusTooManyRequests, ""
	_, err = c.PostMessage(ctx, "xoxb-1", "C1", nil)
	var e *Error
	if !errors.As(err, &e) || !Temporary(err) || e.RetryAfter != 7*time.Second {
		t.Fatalf("rate limited: %v", err)
	}
	status = http.StatusBadGateway
	if _, err = c.PostMessage(ctx, "xoxb-1", "C1", nil); !Temporary(err) {
		t.Fatalf("bad gateway: %v", err)
	}
	status, answer = http.StatusOK, "<html>"
	if _, err = c.PostMessage(ctx, "xoxb-1", "C1", nil); Code(err) != "invalid_response" {
		t.Fatalf("not JSON: %v", err)
	}
}
