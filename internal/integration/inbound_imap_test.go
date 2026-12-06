package integration

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

// mailServer is an in-memory IMAP server with one mailbox, desk@mail.test (password "secret").
type mailServer struct {
	t    *testing.T
	addr *net.TCPAddr
	user *imapmemserver.User
}

func newMailServer(t *testing.T) *mailServer {
	t.Helper()
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("desk@mail.test", "secret")
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	mem.AddUser(user)
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}},
		InsecureAuth: true,
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return &mailServer{t: t, addr: ln.Addr().(*net.TCPAddr), user: user}
}

// env is the mailbox's settings for newEnv, plus any others.
func (m *mailServer) env(extra ...string) []envOption {
	opts := []envOption{
		withEnv("WFM_INBOUND_IMAP_HOST", "127.0.0.1"), withEnv("WFM_INBOUND_IMAP_PORT", fmt.Sprint(m.addr.Port)), withEnv("WFM_INBOUND_IMAP_TLS", "none"),
		withEnv("WFM_INBOUND_IMAP_USERNAME", "desk@mail.test"), withEnv("WFM_INBOUND_IMAP_PASSWORD", "secret"),
	}
	for i := 0; i+1 < len(extra); i += 2 {
		opts = append(opts, withEnv(extra[i], extra[i+1]))
	}
	return opts
}

func (m *mailServer) deliver(msg email) {
	m.t.Helper()
	if _, err := m.user.Append("INBOX", bytes.NewReader(msg.raw()), &imap.AppendOptions{}); err != nil {
		m.t.Fatal(err)
	}
}

// count is the number of messages (all, unread) in a folder; -1 when it doesn't exist.
func (m *mailServer) count(folder string) (int, int) {
	m.t.Helper()
	st, err := m.user.Status(folder, &imap.StatusOptions{NumMessages: true, NumUnseen: true})
	if err != nil {
		return -1, -1
	}
	return int(*st.NumMessages), int(*st.NumUnseen)
}

func (e *Env) pollMailbox() {
	e.t.Helper()
	if err := e.App.ServiceDesk.PollMailbox(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	e.DrainJobs()
}

func mailboxStatus(t *testing.T, admin *Client) map[string]any {
	t.Helper()
	var st obj
	admin.get("/api/v1/admin/email", &st)
	box, _ := st["inbound"].(map[string]any)["mailbox"].(map[string]any)
	if box == nil {
		t.Fatalf("no mailbox in %v", st["inbound"])
	}
	return box
}

func TestMailboxMovesWhatItTakes(t *testing.T) {
	m := newMailServer(t)
	e := newEnv(t, m.env()...)
	admin, agent := serviceDesk(t, e, "HELP")
	admin.addCustomer("HELP", "carol@customer.test", "Carol Customer")
	deskTakesEmail(t, admin, "Get IT help", "customers")

	// The desk says where its mail goes; there is no webhook without a token.
	var d obj
	admin.get("/api/v1/projects/HELP/service-desk", &d)
	eq(t, d["email"].(map[string]any)["receiving"], any(true), "receiving")
	eq(t, str(d, "email", "mailbox"), "desk@mail.test", "the mailbox")
	if _, ok := d["email"].(map[string]any)["webhookUrl"]; ok {
		t.Fatal("no webhook without WFM_INBOUND_EMAIL_TOKEN")
	}
	eq(t, e.anon().do("POST", "/hooks/email/inbound", email{from: "a@b.test", subject: "x", body: "y"}.raw(), "Content-Type", "message/rfc822").Status, 404, "webhook off")
	eq(t, mailboxStatus(t, admin)["lastPollAt"], nil, "not polled yet")

	m.deliver(email{from: "Carol <carol@customer.test>", subject: "Monitor flickers", body: "Since this morning.", messageID: "flicker@customer.test"})
	m.deliver(email{from: "dan@elsewhere.test", to: "sales@desk.test", subject: "Pricing", body: "?", messageID: "pricing@elsewhere.test"})
	e.pollMailbox()
	eq(t, e.inboundOutcome("flicker@customer.test"), "processed request:", "a request")
	eq(t, e.inboundOutcome("pricing@elsewhere.test"), "rejected: No service desk has the address it was sent to.", "no desk")
	eq(t, str(agent.issue(lastRequestKey(t, agent)), "summary"), "Monitor flickers", "the request")
	var via string
	if err := e.Pool.QueryRow(context.Background(), `SELECT received_via FROM inbound_emails WHERE message_id = 'flicker@customer.test'`).Scan(&via); err != nil {
		t.Fatal(err)
	}
	eq(t, via, "imap", "read from the mailbox")
	all, _ := m.count("INBOX")
	eq(t, all, 0, "the inbox is emptied")
	moved, _ := m.count("Workflow/Processed")
	eq(t, moved, 2, "into the processed folder, which was created")
	box := mailboxStatus(t, admin)
	eq(t, box["lastFetched"], any(2.0), "two taken")
	eq(t, box["lastError"], nil, "no error")
	eq(t, str(box, "processedFolder"), "Workflow/Processed", "processed folder")

	// Stored before a crash, so not moved: the next poll moves it without storing it twice.
	again := email{from: "carol@customer.test", subject: "Keyboard", body: "Sticky keys", messageID: "keyboard@customer.test"}
	if _, err := e.App.ServiceDesk.ReceiveEmail(context.Background(), again.raw(), "imap", ""); err != nil {
		t.Fatal(err)
	}
	m.deliver(again)
	e.pollMailbox()
	var n int
	if err := e.Pool.QueryRow(context.Background(), `SELECT count(*) FROM inbound_emails WHERE message_id = 'keyboard@customer.test'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	eq(t, n, 1, "stored once")
	eq(t, len(agent.search(`project = HELP AND summary ~ "Keyboard"`)), 1, "one request")
	all, _ = m.count("INBOX")
	eq(t, all, 0, "moved")
	eq(t, mailboxStatus(t, admin)["lastFetched"], any(1.0), "one taken")
}

func TestMailboxMarksReadAndRejectsLargeMail(t *testing.T) {
	m := newMailServer(t)
	e := newEnv(t, m.env("WFM_INBOUND_IMAP_MARK_READ", "true", "WFM_INBOUND_EMAIL_MAX_MB", "1")...)
	admin, _ := serviceDesk(t, e, "HELP")
	admin.addCustomer("HELP", "carol@customer.test", "Carol Customer")
	deskTakesEmail(t, admin, "Get IT help", "customers")

	m.deliver(email{from: "carol@customer.test", subject: "Printer", body: "Jammed", messageID: "printer@customer.test"})
	m.deliver(email{from: "carol@customer.test", subject: "Scan of the contract", body: strings.Repeat("x", 1100<<10), messageID: "big@customer.test"})
	e.pollMailbox()
	eq(t, e.inboundOutcome("printer@customer.test"), "processed request:", "a request")
	eq(t, e.inboundOutcome("big@customer.test"), "rejected: Larger than 1 MB.", "too large")
	var log []obj
	admin.get("/api/v1/projects/HELP/service-desk/emails", &log)
	found := false
	for _, l := range log {
		found = found || str(l, "subject") == "Scan of the contract"
	}
	if !found {
		t.Fatal("the desk's admins don't see the large email")
	}
	all, unread := m.count("INBOX")
	eq(t, all, 2, "left in the inbox")
	eq(t, unread, 0, "marked read")
	if moved, _ := m.count("Workflow/Processed"); moved != -1 {
		t.Fatal("no processed folder when marking read")
	}
	// Read messages aren't taken again.
	e.pollMailbox()
	eq(t, mailboxStatus(t, admin)["lastFetched"], any(0.0), "nothing new")
}

func TestMailboxSignInFailure(t *testing.T) {
	m := newMailServer(t)
	e := newEnv(t, m.env("WFM_INBOUND_IMAP_PASSWORD", "wrong")...)
	admin := e.login("ada@example.com", "Ada Admin")
	m.deliver(email{from: "carol@customer.test", subject: "Hello", body: "Hi"})
	e.pollMailbox() // a failed poll is recorded, not retried as a job failure
	box := mailboxStatus(t, admin)
	if !strings.Contains(str(box, "lastError"), "signing in as desk@mail.test") {
		t.Fatalf("lastError = %v", box["lastError"])
	}
	eq(t, box["lastSuccessAt"], nil, "never worked")
	all, _ := m.count("INBOX")
	eq(t, all, 1, "nothing taken")
	eq(t, e.inboundCount(), 0, "nothing stored")
}
