package mail

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"strings"
	"testing"
	"time"

	"github.com/workflowproj/workflow/internal/jobs"
)

func TestBuildAlternative(t *testing.T) {
	m := Message{To: []string{"ada@example.com"}, Subject: "PLAT-12 assigned to you — “Checkout”", Text: "Hello\nworld", HTML: "<p>Hello</p>",
		Headers: map[string]string{"list-unsubscribe": "<https://wfm.example.com/u/x>"}}
	raw, err := m.Build("Workflow <wfm@example.com>", time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := netmail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	subject, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if subject != m.Subject {
		t.Fatalf("subject = %q", subject)
	}
	if msg.Header.Get("List-Unsubscribe") == "" {
		t.Fatal("custom headers are kept")
	}
	if id := msg.Header.Get("Message-ID"); !strings.HasSuffix(id, "@wfm>") {
		t.Fatalf("Message-ID = %q", id)
	}
	// A Message-ID of the caller's replaces the random one.
	m.Headers["Message-Id"] = "<r.token@wfm.example.com>"
	raw, _ = m.Build("Workflow <wfm@example.com>", time.Unix(0, 0))
	if n := strings.Count(string(raw), "Message-Id:") + strings.Count(string(raw), "Message-ID:"); n != 1 {
		t.Fatalf("%d Message-ID headers", n)
	}
	if again, _ := netmail.ReadMessage(strings.NewReader(string(raw))); again.Header.Get("Message-ID") != "<r.token@wfm.example.com>" {
		t.Fatalf("Message-ID = %q", again.Header.Get("Message-ID"))
	}
	delete(m.Headers, "Message-Id")
	_, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	r := multipart.NewReader(msg.Body, params["boundary"])
	var bodies []string
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(quotedprintable.NewReader(p))
		bodies = append(bodies, p.Header.Get("Content-Type")+"|"+string(b))
	}
	if len(bodies) != 2 || !strings.Contains(bodies[0], "text/plain") || !strings.Contains(bodies[0], "Hello\r\nworld") || !strings.Contains(bodies[1], "<p>Hello</p>") {
		t.Fatalf("parts = %q", bodies)
	}
}

func TestMemoryMailbox(t *testing.T) {
	m := &Memory{Max: 2}
	for _, to := range []string{"a@x", "b@x", "a@x"} {
		_ = m.Send(context.Background(), Message{To: []string{to}, Subject: to, Text: "t"})
	}
	if got := len(m.Messages("")); got != 2 {
		t.Fatalf("keeps the last Max: %d", got)
	}
	if got := m.Messages("A@X"); len(got) != 1 {
		t.Fatalf("filter by recipient: %d", len(got))
	}
}

func TestBuildInlineImage(t *testing.T) {
	m := Message{
		To: []string{"a@example.com"}, Subject: "Hi", Text: "Hello", HTML: `<img src="cid:wfm-logo"><p>Hello</p>`,
		Inline: []Inline{{CID: "wfm-logo", ContentType: "image/png", Data: bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, 100)}},
	}
	raw, err := m.Build("Workflow <wfm@example.com>", time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	mt, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if mt != "multipart/alternative" {
		t.Fatalf("top level is %s", mt)
	}
	alt := multipart.NewReader(msg.Body, params["boundary"])
	text, err := alt.NextPart()
	if err != nil || !strings.HasPrefix(text.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("first part: %v %v", text, err)
	}
	rel, err := alt.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	mt, params, _ = mime.ParseMediaType(rel.Header.Get("Content-Type"))
	if mt != "multipart/related" {
		t.Fatalf("second part is %s", mt)
	}
	parts := multipart.NewReader(rel, params["boundary"])
	html, err := parts.NextPart()
	if err != nil || !strings.HasPrefix(html.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("html part: %v %v", html, err)
	}
	if b, _ := io.ReadAll(quotedprintable.NewReader(html)); !strings.Contains(string(b), "cid:wfm-logo") {
		t.Fatalf("html: %s", b)
	}
	img, err := parts.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if img.Header.Get("Content-ID") != "<wfm-logo>" || img.Header.Get("Content-Type") != "image/png" || img.Header.Get("Content-Disposition") != "inline" {
		t.Fatalf("image headers: %v", img.Header)
	}
	enc, _ := io.ReadAll(img)
	for _, line := range strings.Split(strings.TrimSpace(string(enc)), "\r\n") {
		if len(line) > 76 {
			t.Fatalf("base64 line of %d characters", len(line))
		}
	}
	got, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(enc), "\r\n", ""))
	if err != nil || !bytes.Equal(got, m.Inline[0].Data) {
		t.Fatalf("image data does not round-trip: %v", err)
	}
	if _, err := parts.NextPart(); err != io.EOF {
		t.Fatalf("extra part: %v", err)
	}
	// It survives the queue.
	if back := FromJob(jobs.SendEmail{Inline: m.Inline}); len(back.Inline) != 1 || back.Inline[0].CID != "wfm-logo" {
		t.Fatalf("queued message lost its image: %+v", back.Inline)
	}
}
