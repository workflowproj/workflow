package integration

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/workflowproj/workflow/internal/jobs"
)

// ---------------------------------------------------------------------------
// Helpers for email to the service desk

const inboundToken = "inbound-test-token-0123456789abcdef"

func withInboundEmail(extra ...string) []envOption {
	opts := []envOption{withEnv("WFM_INBOUND_EMAIL_TOKEN", inboundToken), withEnv("WFM_INBOUND_EMAIL_AUTHSERV_ID", "mx.desk.test")}
	for i := 0; i+1 < len(extra); i += 2 {
		opts = append(opts, withEnv(extra[i], extra[i+1]))
	}
	return opts
}

// email is a message to send to the desk.
type email struct {
	from, to, subject, body string
	messageID               string
	headers                 []string
	attachment              string // a file name: a small PDF is attached
}

func (m email) raw() []byte {
	if m.messageID == "" {
		m.messageID = uuid.NewString() + "@customer.test"
	}
	to := m.to
	if to == "" {
		to = "help@desk.test"
	}
	lines := append([]string{}, m.headers...)
	lines = append(lines, "From: "+m.from, "To: "+to, "Subject: "+m.subject, "Message-ID: <"+m.messageID+">", "Date: Fri, 04 Dec 2026 10:00:00 +0000", "MIME-Version: 1.0")
	if m.attachment == "" {
		lines = append(lines, `Content-Type: text/plain; charset="UTF-8"`, "", m.body)
	} else {
		lines = append(lines, `Content-Type: multipart/mixed; boundary="b"`, "", "--b", `Content-Type: text/plain; charset="UTF-8"`, "", m.body,
			"--b", "Content-Type: application/pdf", `Content-Disposition: attachment; filename="`+m.attachment+`"`, "Content-Transfer-Encoding: base64", "",
			base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 test")), "--b--")
	}
	return []byte(strings.Join(lines, "\r\n"))
}

// sendEmail posts a message to the inbound webhook and processes it.
func (e *Env) sendEmail(m email) Response {
	e.t.Helper()
	r := e.anon().do("POST", "/hooks/email/inbound", m.raw(), "Content-Type", "message/rfc822", "Authorization", "Bearer "+inboundToken)
	if r.Status != 202 {
		e.t.Fatalf("inbound webhook: %d %s", r.Status, r.Body)
	}
	e.DrainJobs()
	return r
}

// inboundOutcome is what became of the email with a Message-ID: "status outcome: reason".
func (e *Env) inboundOutcome(messageID string) string {
	e.t.Helper()
	var status, outcome, reason string
	err := e.Pool.QueryRow(context.Background(),
		`SELECT status, coalesce(outcome, ''), coalesce(reason, '') FROM inbound_emails WHERE message_id = $1`, messageID).Scan(&status, &outcome, &reason)
	if err != nil {
		e.t.Fatalf("email %s: %v", messageID, err)
	}
	if outcome != "" {
		status += " " + outcome
	}
	return strings.TrimSpace(status + ": " + reason)
}

func (e *Env) inboundCount() int {
	var n int
	if err := e.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inbound_emails`).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// deskTakesEmail gives HELP the address help@desk.test, taking new requests of a type.
func deskTakesEmail(t *testing.T, admin *Client, requestType, senders string) {
	t.Helper()
	admin.must("PATCH", "/api/v1/projects/HELP/service-desk", obj{
		"emailAddress": "Help@Desk.test", "emailRequestTypeId": str(admin.requestType("HELP", requestType), "id"), "emailSenders": senders,
	}, 200, nil)
}

// lastRequestKey is the newest issue in HELP.
func lastRequestKey(t *testing.T, agent *Client) string {
	t.Helper()
	ks := agent.search(`project = HELP ORDER BY created DESC, key DESC`)
	if len(ks) == 0 {
		t.Fatal("no requests")
	}
	return ks[0]
}

// ---------------------------------------------------------------------------

func TestInboundEmailWebhook(t *testing.T) {
	// Not set up: there is nothing there.
	off := newEnv(t)
	eq(t, off.anon().do("POST", "/hooks/email/inbound", email{from: "a@b.test", subject: "x", body: "y"}.raw(), "Content-Type", "message/rfc822").Status, 404, "not configured")

	e := newEnv(t, withInboundEmail("WFM_INBOUND_EMAIL_MAX_MB", "1")...)
	anon := e.anon()
	msg := email{from: "Carol <carol@customer.test>", subject: "Hello", body: "Hi", messageID: "first@customer.test"}
	post := func(body []byte, hdr ...string) Response {
		return anon.do("POST", "/hooks/email/inbound", body, hdr...)
	}
	eq(t, post(msg.raw(), "Content-Type", "message/rfc822").Status, 401, "no token")
	eq(t, post(msg.raw(), "Content-Type", "message/rfc822", "Authorization", "Bearer wrong-token-0123456789abcdef").Status, 401, "wrong token")
	r := post(msg.raw(), "Content-Type", "message/rfc822", "Authorization", "Bearer "+inboundToken)
	eq(t, r.Status, 202, "bearer token")
	eq(t, strings.TrimSpace(string(r.Body)), `{"result":"accepted"}`, "stored")
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("anyone:"+inboundToken))
	eq(t, strings.TrimSpace(string(post(msg.raw(), "Content-Type", "message/rfc822", "Authorization", basic).Body)), `{"result":"duplicate"}`, "the same message again (basic auth)")
	eq(t, e.inboundCount(), 1, "stored once")

	// The forms mail services send.
	form := func(fields map[string]string) ([]byte, string) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for k, v := range fields {
			_ = w.WriteField(k, v)
		}
		_ = w.Close()
		return buf.Bytes(), w.FormDataContentType()
	}
	sg, sgType := form(map[string]string{"email": string(email{from: "a@customer.test", subject: "SendGrid", body: "x", messageID: "sg@customer.test"}.raw()), "envelope": `{"to":["help@desk.test"],"from":"a@customer.test"}`})
	eq(t, post(sg, "Content-Type", sgType, "Authorization", basic).Status, 202, "SendGrid")
	mg, mgType := form(map[string]string{"body-mime": string(email{from: "a@customer.test", subject: "Mailgun", body: "x", messageID: "mg@customer.test"}.raw()), "recipient": "help@desk.test"})
	eq(t, post(mg, "Content-Type", mgType, "Authorization", basic).Status, 202, "Mailgun")
	// The message as a file, and a URL-encoded form.
	var fileBuf bytes.Buffer
	fw := multipart.NewWriter(&fileBuf)
	part, _ := fw.CreateFormFile("email", "message.eml")
	_, _ = part.Write(email{from: "a@customer.test", subject: "File", body: "x", messageID: "file@customer.test"}.raw())
	_ = fw.WriteField("recipient", "help@desk.test")
	_ = fw.Close()
	eq(t, post(fileBuf.Bytes(), "Content-Type", fw.FormDataContentType(), "Authorization", basic).Status, 202, "the message as a file")
	encoded := url.Values{"body-mime": {string(email{from: "a@customer.test", subject: "Encoded", body: "x", messageID: "encoded@customer.test"}.raw())}}.Encode()
	eq(t, post([]byte(encoded), "Content-Type", "application/x-www-form-urlencoded", "Authorization", basic).Status, 202, "a URL-encoded form")
	pm, _ := json.Marshal(map[string]string{"RawEmail": string(email{from: "a@customer.test", subject: "Postmark", body: "x", messageID: "pm@customer.test"}.raw()), "OriginalRecipient": "help@desk.test"})
	eq(t, post(pm, "Content-Type", "application/json", "Authorization", basic).Status, 202, "Postmark")
	bad, badType := form(map[string]string{"text": "no raw message"})
	eq(t, post(bad, "Content-Type", badType, "Authorization", basic).Status, 400, "a form without the message")
	eq(t, post([]byte{}, "Content-Type", "message/rfc822", "Authorization", basic).Status, 400, "empty")
	eq(t, post([]byte("<p>hi</p>"), "Content-Type", "text/html", "Authorization", basic).Status, 415, "not a message")
	big := email{from: "a@customer.test", subject: "Big", body: strings.Repeat("x", 1100<<10)}
	eq(t, post(big.raw(), "Content-Type", "message/rfc822", "Authorization", basic).Status, 413, "over WFM_INBOUND_EMAIL_MAX_MB")
	eq(t, post([]byte("--x\r\nbroken"), "Content-Type", "multipart/form-data; boundary=x", "Authorization", basic).Status, 400, "a broken form")
	eq(t, e.inboundCount(), 6, "six stored")

	// No desk has the address: each is rejected, with the reason.
	e.DrainJobs()
	for _, id := range []string{"first@customer.test", "sg@customer.test", "mg@customer.test", "file@customer.test", "encoded@customer.test", "pm@customer.test"} {
		eq(t, e.inboundOutcome(id), "rejected: No service desk has the address it was sent to.", id)
	}
	// Unreadable mail is kept as rejected, so the attempt shows.
	eq(t, post([]byte("\x00\x01 not mail"), "Content-Type", "message/rfc822", "Authorization", basic).Status, 202, "unreadable")
}

func TestEmailNewRequests(t *testing.T) {
	e := oidcEnv(t, newFakeIdP(t), withInboundEmail()...) // example.com signs in with single sign-on
	admin, agent := serviceDesk(t, e, "HELP")
	carol := admin.addCustomer("HELP", "carol@customer.test", "Carol Customer")
	deskTakesEmail(t, admin, "Get IT help", "customers")

	// A customer emails the desk: a request of the email request type, from them.
	e.sendEmail(email{from: "Carol Customer <Carol@Customer.test>", subject: "Fwd: VPN *drops* every hour", messageID: "vpn@customer.test",
		body: "# Not a heading\nSince Monday.\n\n[click](javascript:alert(1)) <b>hi</b>", attachment: "vpn-log.pdf"})
	eq(t, e.inboundOutcome("vpn@customer.test"), "processed request:", "a new request")
	key := lastRequestKey(t, agent)
	i := agent.issue(key)
	eq(t, str(i, "summary"), "VPN *drops* every hour", "the subject, without Fwd:")
	eq(t, str(i, "description"), "\\# Not a heading\\\nSince Monday.\n\n\\[click\\](javascript:alert(1)) \\<b\\>hi\\</b\\>", "the body, as text")
	eq(t, str(i, "reporter", "email"), "carol@customer.test", "reported by the sender")
	sr := agent.serviceRequest(key)
	eq(t, str(sr, "channel"), "email", "raised by email")
	eq(t, str(sr, "requestType", "name"), "Get IT help", "the email request type")
	var view obj
	carol.get("/api/v1/portal/requests/"+key, &view)
	eq(t, str(view, "role"), "reporter", "Carol's request in the help centre")
	files := view["attachments"].([]any)
	eq(t, len(files), 1, "the attachment, which the customer sees")
	eq(t, str(files[0].(map[string]any), "filename"), "vpn-log.pdf", "file name")

	// The "received" email can be answered: it comes from the desk's address, with a signed id.
	var received *struct{ text, replyTo, id, loop string }
	for _, m := range e.mailTo("carol@customer.test") {
		if strings.Contains(m.Subject, key) {
			received = &struct{ text, replyTo, id, loop string }{m.Text, m.Headers["Reply-To"], m.Headers["Message-ID"], m.Headers["X-Workflow-Loop"]}
		}
	}
	if received == nil {
		t.Fatal("no email about the new request")
	}
	eq(t, received.replyTo, "help@desk.test", "Reply-To")
	eq(t, received.loop, key, "loop header")
	if !strings.HasPrefix(received.text, "##- Reply above this line -##") || !strings.HasPrefix(received.id, "<") {
		t.Fatalf("reply marker or id missing: %q %q", received.text[:40], received.id)
	}

	// Strangers are turned away while the desk takes email from its customers only...
	e.sendEmail(email{from: "dan@elsewhere.test", subject: "Hello", body: "Hi", messageID: "dan1@elsewhere.test"})
	eq(t, e.inboundOutcome("dan1@elsewhere.test"), "rejected: The sender isn't a customer of the desk.", "stranger")
	// ...and become customers when it takes email from anyone, except at sign-in domains.
	admin.must("PATCH", "/api/v1/projects/HELP/service-desk", obj{"emailSenders": "anyone"}, 200, nil)
	e.sendEmail(email{from: "Dan Davies <dan@elsewhere.test>", subject: "Printer", body: "It jams.", messageID: "dan2@elsewhere.test"})
	eq(t, e.inboundOutcome("dan2@elsewhere.test"), "processed request:", "a stranger's request")
	var customers []obj
	agent.get("/api/v1/projects/HELP/customers", &customers)
	if !strings.Contains(fmt.Sprint(customers), "dan@elsewhere.test") {
		t.Fatal("the sender was not made a customer of the desk")
	}
	dan := e.login("dan@elsewhere.test", "Dan Davies")
	eq(t, str(dan.Me, "orgRole"), "customer", "a customer account")
	e.sendEmail(email{from: "newhire@example.com", subject: "Laptop", body: "Hi", messageID: "sso@example.com"})
	eq(t, e.inboundOutcome("sso@example.com"), "rejected: The sender's address is at a domain that signs in with single sign-on.", "sign-in domain")

	// Machines are never answered.
	for id, h := range map[string]string{
		"auto@customer.test": "Auto-Submitted: auto-replied", "bulk@customer.test": "Precedence: bulk",
		"loop@customer.test": "X-Workflow-Loop: HELP-1", "ooo@customer.test": "X-Autoreply: yes",
	} {
		e.sendEmail(email{from: "carol@customer.test", subject: "Out of office", body: "Away", messageID: id, headers: []string{h}})
		if got := e.inboundOutcome(id); !strings.HasPrefix(got, "ignored: Sent automatically") {
			t.Errorf("%s: %s", h, got)
		}
	}
	e.sendEmail(email{from: "MAILER-DAEMON@mx.customer.test", subject: "Undeliverable", body: "x", messageID: "bounce@customer.test"})
	eq(t, e.inboundOutcome("bounce@customer.test"), "ignored: Sent automatically (sent from mailer-daemon@mx.customer.test).", "bounce")
	e.sendEmail(email{from: "help@desk.test", subject: "Loop", body: "x", messageID: "self@desk.test"})
	eq(t, e.inboundOutcome("self@desk.test"), "ignored: Sent from a service desk's own address.", "the desk's own address")
	e.sendEmail(email{from: "Workflow <workflow@localhost>", subject: "Loop", body: "x", messageID: "from@desk.test"})
	eq(t, e.inboundOutcome("from@desk.test"), "ignored: Sent from a service desk's own address.", "Workflow's From address")
	eq(t, len(agent.search(`project = HELP`)), 2, "only the two requests")

	// One sender can't flood the desk.
	var projectID uuid.UUID
	if err := e.Pool.QueryRow(context.Background(), `SELECT id FROM projects WHERE key = 'HELP'`).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	for n := range 18 {
		e.exec(`INSERT INTO inbound_emails (message_id, received_via, from_address, subject, size, status, project_id) VALUES ($1, 'webhook', 'carol@customer.test', 'x', 1, 'processed', $2)`,
			fmt.Sprintf("flood%d@customer.test", n), projectID)
	}
	e.sendEmail(email{from: "carol@customer.test", subject: "Twentieth", body: "x", messageID: "twenty@customer.test"})
	eq(t, e.inboundOutcome("twenty@customer.test"), "processed request:", "twenty in an hour")
	e.sendEmail(email{from: "carol@customer.test", subject: "Twenty-first", body: "x", messageID: "twentyone@customer.test"})
	eq(t, e.inboundOutcome("twentyone@customer.test"), "rejected: More than 20 emails from this sender in an hour.", "over the limit")

	// A desk without an email request type takes replies only; an archived desk takes nothing.
	admin.must("PATCH", "/api/v1/projects/HELP/service-desk", obj{"emailRequestTypeId": ""}, 200, nil)
	e.sendEmail(email{from: "dan@elsewhere.test", subject: "Another", body: "x", messageID: "replies-only@elsewhere.test"})
	eq(t, e.inboundOutcome("replies-only@elsewhere.test"), "rejected: The desk doesn't take new requests by email: choose a request type in its email settings.", "replies only")
	admin.must("POST", "/api/v1/projects/HELP/archive", nil, 200, nil)
	e.sendEmail(email{from: "dan@elsewhere.test", subject: "Closed?", body: "x", messageID: "closed@elsewhere.test"})
	eq(t, e.inboundOutcome("closed@elsewhere.test"), "rejected: The desk is closed.", "archived")
	// An archived desk's settings, the email log among them, are closed until it is restored.
	admin.must("GET", "/api/v1/projects/HELP/service-desk/emails", nil, 409, nil)
	admin.must("POST", "/api/v1/projects/HELP/restore", nil, 200, nil)

	// The desk's admins see what became of each email; agents don't.
	var log []obj
	admin.get("/api/v1/projects/HELP/service-desk/emails", &log)
	eq(t, str(log[0], "status"), "rejected", "newest first")
	eq(t, str(log[0], "reason"), "The desk is closed.", "reason")
	found := false
	for _, l := range log {
		if str(l, "subject") == "Fwd: VPN *drops* every hour" {
			found = true
			eq(t, str(l, "issueKey"), key, "the request it raised")
			eq(t, str(l, "outcome"), "request", "outcome")
		}
	}
	if !found {
		t.Fatal("the first email is not in the log")
	}
	agent.must("GET", "/api/v1/projects/HELP/service-desk/emails", nil, 403, nil)
}

func TestEmailReplies(t *testing.T) {
	e := newEnv(t, withInboundEmail()...)
	admin, agent := serviceDesk(t, e, "HELP")
	admin.addCustomer("HELP", "carol@customer.test", "Carol Customer")
	admin.addCustomer("HELP", "dave@customer.test", "Dave Davies")
	deskTakesEmail(t, admin, "Get IT help", "customers")

	// A request by email; Carol answers the "received" email before anyone replies.
	e.sendEmail(email{from: "carol@customer.test", subject: "Wi-Fi is slow", body: "On floor 2.", messageID: "wifi@customer.test"})
	key := lastRequestKey(t, agent)
	var issueID uuid.UUID
	if err := e.Pool.QueryRow(context.Background(), `SELECT issue_id FROM inbound_emails WHERE message_id = 'wifi@customer.test'`).Scan(&issueID); err != nil {
		t.Fatal(err)
	}
	signedID := func(addr string) string {
		t.Helper()
		id := ""
		for _, m := range e.mailTo(addr) {
			if strings.Contains(m.Subject, key) {
				id = m.Headers["Message-ID"]
			}
		}
		if id == "" {
			t.Fatalf("no email about %s to %s", key, addr)
		}
		return id
	}
	received := signedID("carol@customer.test")
	e.sendEmail(email{from: "carol@customer.test", subject: "Re: [" + key + "] Wi-Fi is slow", messageID: "r1@customer.test",
		headers: []string{"In-Reply-To: " + received, "References: " + received},
		body:    "Also on floor 3.\n\nOn Fri, 4 Dec 2026 at 10:00, HELP Help <help@desk.test> wrote:\n> ##- Reply above this line -##\n> We received your request"})
	eq(t, e.inboundOutcome("r1@customer.test"), "processed reply:", "matched by the signed id")
	var comments []obj
	agent.get("/api/v1/issues/"+key+"/comments", &comments)
	eq(t, len(comments), 1, "one comment")
	eq(t, str(comments[0], "body"), "Also on floor 3.", "the new text only")
	eq(t, str(comments[0], "visibility"), "public", "a reply the customer sees")
	eq(t, str(comments[0], "via"), "email", "via email")
	eq(t, str(comments[0], "author", "email"), "carol@customer.test", "from Carol")
	eq(t, str(slaOf(agent.serviceRequest(key), "first_response"), "state"), "running", "the customer's reply is not a response")
	var hist []obj
	agent.get("/api/v1/issues/"+key+"/history", &hist)
	labelled := false
	for _, h := range hist {
		labelled = labelled || (str(h, "field") == "comment" && str(h, "to") == "Reply by email")
	}
	if !labelled {
		t.Fatal(`no "Reply by email" in the history`)
	}

	// The agent asks for more; Carol's emailed answer hands the request back to support.
	agent.must("POST", "/api/v1/issues/"+key+"/comments", obj{"body": "Which room?", "visibility": "public"}, 201, nil)
	agent.transitionTo(key, "wait-for-customer", nil)
	eq(t, statusName(agent.issue(key)), "Waiting for customer", "waiting")
	asked := signedID("carol@customer.test")
	if asked == received {
		t.Fatal("each email gets its own id")
	}
	e.sendEmail(email{from: "carol@customer.test", subject: "Re: [" + key + "] Wi-Fi is slow", messageID: "r2@customer.test",
		headers: []string{"In-Reply-To: " + asked}, body: "Room 2.14"})
	eq(t, e.inboundOutcome("r2@customer.test"), "processed reply:", "reply")
	eq(t, statusName(agent.issue(key)), "Waiting for support", "handed back")

	// Matched by the thread every email about the issue belongs to.
	host := strings.TrimPrefix(e.Srv.URL, "http://")
	host = host[:strings.LastIndex(host, ":")]
	thread := "<issue." + issueID.String() + "@" + host + ">"
	e.sendEmail(email{from: "carol@customer.test", subject: "Wi-Fi", messageID: "r3@customer.test", headers: []string{"References: <other@x.test> " + thread}, body: "Still slow."})
	eq(t, e.inboundOutcome("r3@customer.test"), "processed reply:", "by thread")

	// By "[KEY]" in the subject only when the trusted server says the sender passed DMARC.
	e.sendEmail(email{from: "carol@customer.test", subject: "Re: [" + key + "] Wi-Fi", messageID: "r4@customer.test", body: "Any news?",
		headers: []string{"Authentication-Results: mx.desk.test; dmarc=pass header.from=customer.test"}})
	eq(t, e.inboundOutcome("r4@customer.test"), "processed reply:", "by subject, with DMARC")
	e.sendEmail(email{from: "carol@customer.test", subject: "Re: [" + key + "] Wi-Fi", messageID: "r5@customer.test", body: "Hello?",
		headers: []string{"Authentication-Results: evil.test; dmarc=pass header.from=customer.test"}})
	eq(t, e.inboundOutcome("r5@customer.test"), "processed request:", "an untrusted pass: a new request")
	// A tampered id matches nothing.
	tampered := strings.Replace(asked, "r1", "r2", 1)
	tampered = tampered[:5] + "x" + tampered[6:]
	e.sendEmail(email{from: "carol@customer.test", subject: "Re: Wi-Fi", messageID: "r6@customer.test", headers: []string{"In-Reply-To: " + tampered}, body: "Hm"})
	eq(t, e.inboundOutcome("r6@customer.test"), "processed request:", "a tampered id: a new request")
	agent.get("/api/v1/issues/"+key+"/comments", &comments)
	eq(t, len(comments), 5, "three of Carol's replies by email after the first, and the agent's")

	// Only people on the request may reply, and agents reply in Workflow.
	e.sendEmail(email{from: "dave@customer.test", subject: "Re: Wi-Fi", messageID: "r7@customer.test", headers: []string{"References: " + thread}, body: "Me too"})
	eq(t, e.inboundOutcome("r7@customer.test"), "rejected: A reply to "+key+" from someone who isn't on the request.", "not on the request")
	e.sendEmail(email{from: "aaron@example.com", subject: "Re: Wi-Fi", messageID: "r8@customer.test", headers: []string{"References: " + thread}, body: "On it"})
	eq(t, e.inboundOutcome("r8@customer.test"), "rejected: A reply to "+key+" from one of the desk's agents: agents reply in Workflow.", "agent")
	// Once shared with Dave, he can.
	agent.must("POST", "/api/v1/issues/"+key+"/participants", obj{"email": "dave@customer.test"}, 200, nil)
	e.sendEmail(email{from: "dave@customer.test", subject: "Re: Wi-Fi", messageID: "r9@customer.test", headers: []string{"References: " + thread}, body: "Me too"})
	eq(t, e.inboundOutcome("r9@customer.test"), "processed reply:", "a participant")

	// Nothing new to add: ignored. Quoted text only.
	e.sendEmail(email{from: "carol@customer.test", subject: "Re: Wi-Fi", messageID: "r10@customer.test", headers: []string{"References: " + thread}, body: "> earlier text"})
	eq(t, e.inboundOutcome("r10@customer.test"), "ignored: A reply to "+key+" with nothing new in it.", "nothing new")

	// A job run twice adds the reply once.
	agent.get("/api/v1/issues/"+key+"/comments", &comments)
	before := len(comments)
	r := e.anon().do("POST", "/hooks/email/inbound", email{from: "carol@customer.test", subject: "Re: Wi-Fi", messageID: "twice@customer.test", headers: []string{"References: " + thread}, body: "Once"}.raw(),
		"Content-Type", "message/rfc822", "Authorization", "Bearer "+inboundToken)
	eq(t, r.Status, 202, "posted")
	var id int64
	if err := e.Pool.QueryRow(context.Background(), `SELECT id FROM inbound_emails WHERE message_id = 'twice@customer.test'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := e.App.ServiceDesk.ProcessEmail(context.Background(), jobs.InboundEmail{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	e.DrainJobs()
	agent.get("/api/v1/issues/"+key+"/comments", &comments)
	eq(t, len(comments), before+1, "one comment")
}

func TestDeskEmailSettings(t *testing.T) {
	e := newEnv(t, withInboundEmail()...)
	admin, agent := serviceDesk(t, e, "HELP")
	admin.must("POST", "/api/v1/projects", obj{"key": "OPS", "name": "Ops Help", "template": "service"}, 201, nil)

	var d obj
	admin.get("/api/v1/projects/HELP/service-desk", &d)
	eq(t, d["email"].(map[string]any)["receiving"], any(true), "the server receives email")
	eq(t, str(d, "email", "senders"), "customers", "customers by default")
	if !strings.HasSuffix(str(d, "email", "webhookUrl"), "/hooks/email/inbound") {
		t.Fatalf("webhook URL %q", str(d, "email", "webhookUrl"))
	}

	agent.must("PATCH", "/api/v1/projects/HELP/service-desk", obj{"emailAddress": "help@desk.test"}, 403, nil)
	for _, c := range []struct {
		patch obj
		want  int
	}{
		{obj{"emailAddress": "not an address"}, 400},
		{obj{"emailAddress": "Help <help@desk.test>"}, 400},
		{obj{"emailAddress": "workflow@localhost"}, 400}, // Workflow's own From address
		{obj{"emailAddress": "aaron@example.com"}, 400},  // a person's address
		{obj{"emailRequestTypeId": uuid.NewString()}, 400},
		{obj{"emailRequestTypeId": "nope"}, 400},
		{obj{"emailRequestTypeId": str(admin.requestType("OPS", "Get IT help"), "id")}, 400}, // another desk's
		{obj{"emailSenders": "everyone"}, 400},
	} {
		if r := admin.do("PATCH", "/api/v1/projects/HELP/service-desk", c.patch); r.Status != c.want {
			t.Errorf("%v: %d %s", c.patch, r.Status, r.Body)
		}
	}
	// A form asking for more than a summary and a description can't take email.
	admin.must("POST", "/api/v1/projects/HELP/request-types", obj{"name": "Urgent", "issueTypeKey": "incident", "icon": "bug",
		"fields": []obj{{"field": "summary", "label": "What?", "required": true}, {"field": "priority", "label": "How urgent?", "required": true}}}, 201, nil)
	r := admin.do("PATCH", "/api/v1/projects/HELP/service-desk", obj{"emailRequestTypeId": str(admin.requestType("HELP", "Urgent"), "id")})
	eq(t, r.Status, 400, "a required priority")
	if !strings.Contains(string(r.Body), "how urgent?") {
		t.Fatalf("names the field: %s", r.Body)
	}

	admin.must("PATCH", "/api/v1/projects/HELP/service-desk", obj{"emailAddress": " Help@Desk.test ", "emailRequestTypeId": str(admin.requestType("HELP", "Request a change"), "id")}, 200, &d)
	eq(t, str(d, "email", "address"), "help@desk.test", "stored in lower case")
	eq(t, str(d, "email", "requestType", "name"), "Request a change", "a required description is fine")
	eq(t, admin.do("PATCH", "/api/v1/projects/OPS/service-desk", obj{"emailAddress": "HELP@desk.test"}).Status, 409, "another desk's address")
	admin.must("PATCH", "/api/v1/projects/HELP/service-desk", obj{"emailAddress": "help@desk.test"}, 200, nil) // its own again
	var audit []obj
	admin.get("/api/v1/admin/audit?action=service_desk.update", &audit)
	if !strings.Contains(fmt.Sprint(audit), "help@desk.test") {
		t.Fatalf("audited: %v", audit)
	}

	// The organisation's email status shows email in.
	var st obj
	admin.get("/api/v1/admin/email", &st)
	in := st["inbound"].(map[string]any)
	eq(t, in["receiving"], any(true), "receiving")
	eq(t, in["desks"], any(1.0), "one desk with an address")
	eq(t, in["maxSizeMb"], any(40.0), "the default cap")
	eq(t, in["trustedAuthservId"], any("mx.desk.test"), "trusted server")

	// Clearing the address stops email.
	admin.must("PATCH", "/api/v1/projects/HELP/service-desk", obj{"emailAddress": ""}, 200, &d)
	if _, ok := d["email"].(map[string]any)["address"]; ok {
		t.Fatal("the address was not cleared")
	}
}

// TestEmailRepliesFromApprovers: approvers decide in the help centre, not by email.
func TestEmailRepliesFromApprovers(t *testing.T) {
	e := newEnv(t, withInboundEmail()...)
	admin, _ := serviceDesk(t, e, "HELP")
	carol := admin.addCustomer("HELP", "carol@customer.test", "Carol Customer")
	dave := admin.addCustomer("HELP", "dave@customer.test", "Dave Manager")
	deskTakesEmail(t, admin, "Get IT help", "customers")
	rt := admin.requestType("HELP", "Request new hardware")
	admin.must("PUT", "/api/v1/request-types/"+str(rt, "id"), obj{
		"name": "Request new hardware", "issueTypeKey": "service_request", "icon": "laptop",
		"fields":   []obj{{"field": "summary", "label": "What do you need?", "required": true}},
		"approval": obj{"mode": "all", "approverIds": []string{dave.id()}, "approvedStatus": "Waiting for support", "declinedStatus": "Declined"},
	}, 200, nil)
	key := str(carol.raise("HELP", str(rt, "id"), obj{"summary": "A monitor"}), "key")
	var issueID string
	if err := e.Pool.QueryRow(context.Background(), `SELECT id::text FROM issues WHERE number = 1`).Scan(&issueID); err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(e.Srv.URL, "http://")
	host = host[:strings.LastIndex(host, ":")]
	e.sendEmail(email{from: "dave@customer.test", subject: "Re: [" + key + "] A monitor", messageID: "approve@customer.test",
		headers: []string{"References: <issue." + issueID + "@" + host + ">"}, body: "Approved"})
	eq(t, e.inboundOutcome("approve@customer.test"), "rejected: A reply to "+key+" from an approver: approvers decide in the help centre.", "approver")
	var view obj
	carol.get("/api/v1/portal/requests/"+key, &view)
	eq(t, len(view["comments"].([]any)), 0, "nothing added")
	eq(t, statusName(view), "Pending approval", "still waiting for the approval")
}
