package servicedesk

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/workflowproj/workflow/internal/config"
	"github.com/workflowproj/workflow/internal/db"
	"github.com/workflowproj/workflow/internal/db/dbq"
)

// Email to the desks from an IMAP mailbox (WFM_INBOUND_IMAP_*): one mailbox, routed by
// recipient like the webhook, so aliases or forwards for several desks can share it. Each poll
// stores new messages exactly as the webhook does and only then moves them to the processed
// folder (or marks them read): a poll that stops in between finds the message again, and the
// Message-ID makes storing it a second time a no-op.

// mailboxBatch is the most messages one poll takes; the next poll takes the rest.
const mailboxBatch = 50

// PollMailbox reads new email from the IMAP mailbox. A failure (the server unreachable, a
// wrong password) is recorded for Administration → Email and logged; the next poll tries again.
func (s *Service) PollMailbox(ctx context.Context) error {
	c := s.Cfg.InboundEmail.IMAP
	if c.Host == "" {
		return nil
	}
	fetched, err := s.pollMailbox(ctx, c)
	var msg *string
	if err != nil {
		m := err.Error()
		msg = &m
		s.Log.Warn("reading the service desk mailbox failed", "host", c.Host, "user", c.Username, "error", err)
	} else if fetched > 0 {
		s.Log.Info("service desk mailbox read", "messages", fetched)
	}
	return s.Q.RecordMailboxPoll(ctx, dbq.RecordMailboxPollParams{Error: msg, Fetched: int32(fetched)})
}

func (s *Service) pollMailbox(ctx context.Context, c config.InboundIMAP) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	cl, err := dialIMAP(c)
	if err != nil {
		return 0, fmt.Errorf("connecting to %s:%d: %w", c.Host, c.Port, err)
	}
	defer cl.Close()
	stop := context.AfterFunc(ctx, func() { _ = cl.Close() }) // a stuck server can't hold the worker
	defer stop()

	if err := cl.Login(c.Username, c.Password).Wait(); err != nil {
		return 0, fmt.Errorf("signing in as %s: %w", c.Username, err)
	}
	defer func() { _ = cl.Logout().Wait() }()
	if !c.MarkRead {
		if err := ensureFolder(cl, c.ProcessedFolder); err != nil {
			return 0, fmt.Errorf("creating the folder %s: %w", c.ProcessedFolder, err)
		}
	}
	sel, err := cl.Select(c.Folder, nil).Wait()
	if err != nil {
		return 0, fmt.Errorf("opening the folder %s: %w", c.Folder, err)
	}
	if sel.NumMessages == 0 {
		return 0, nil
	}
	// Moved messages leave the folder, so every message in it is new; marked ones stay, so only
	// unread ones are.
	criteria := &imap.SearchCriteria{NotFlag: []imap.Flag{imap.FlagDeleted}}
	if c.MarkRead {
		criteria.NotFlag = append(criteria.NotFlag, imap.FlagSeen)
	}
	found, err := cl.UIDSearch(criteria, nil).Wait()
	if err != nil {
		return 0, fmt.Errorf("searching %s: %w", c.Folder, err)
	}
	uids := found.AllUIDs()
	if len(uids) > mailboxBatch {
		uids = uids[:mailboxBatch]
	}
	done := 0
	for _, uid := range uids {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		if err := s.takeMessage(ctx, cl, c, sel.UIDValidity, uid); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

func dialIMAP(c config.InboundIMAP) (*imapclient.Client, error) {
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	opts := &imapclient.Options{TLSConfig: &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}, Dialer: &net.Dialer{Timeout: 30 * time.Second}}
	switch c.TLS {
	case "tls":
		return imapclient.DialTLS(addr, opts)
	case "starttls":
		return imapclient.DialStartTLS(addr, opts)
	}
	return imapclient.DialInsecure(addr, opts)
}

// ensureFolder creates a folder unless it exists.
func ensureFolder(cl *imapclient.Client, name string) error {
	list, err := cl.List("", name, nil).Collect()
	if err != nil {
		return err
	}
	if len(list) > 0 {
		return nil
	}
	return cl.Create(name, nil).Wait()
}

// takeMessage stores one message (or records that it is too large), then moves it out of the
// way or marks it read.
func (s *Service) takeMessage(ctx context.Context, cl *imapclient.Client, c config.InboundIMAP, validity uint32, uid imap.UID) error {
	set := imap.UIDSetNum(uid)
	head, err := cl.Fetch(set, &imap.FetchOptions{UID: true, RFC822Size: true, Envelope: true}).Collect()
	if err != nil {
		return fmt.Errorf("reading message %d: %w", uid, err)
	}
	if len(head) == 0 {
		return nil // gone meanwhile
	}
	limit := s.Cfg.InboundEmail.MaxBytes
	if head[0].RFC822Size > limit {
		if err := s.rejectLarge(ctx, c, validity, uid, head[0], limit); err != nil {
			return err
		}
	} else {
		body, err := cl.Fetch(set, &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{{Peek: true}}}).Collect()
		if err != nil {
			return fmt.Errorf("reading message %d: %w", uid, err)
		}
		if len(body) == 0 || len(body[0].BodySection) == 0 {
			return nil
		}
		if _, err := s.ReceiveEmail(ctx, body[0].BodySection[0].Bytes, "imap", ""); err != nil {
			return err
		}
	}
	if c.MarkRead {
		err = cl.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil).Close()
	} else {
		_, err = cl.Move(set, c.ProcessedFolder).Wait()
	}
	if err != nil {
		return fmt.Errorf("moving message %d out of %s: %w", uid, c.Folder, err)
	}
	return nil
}

// rejectLarge records a message too large to take, against the desk it was for when its
// envelope says, so the desk's admins see it was turned away.
func (s *Service) rejectLarge(ctx context.Context, c config.InboundIMAP, validity uint32, uid imap.UID, m *imapclient.FetchMessageBuffer, limit int64) error {
	reason := fmt.Sprintf("Larger than %d MB.", limit>>20)
	in := dbq.InsertInboundEmailParams{ReceivedVia: "imap", Size: int32(min(m.RFC822Size, 1<<31-1)), Status: "rejected", Reason: &reason}
	in.MessageID = fmt.Sprintf("imap-%d-%d@%s", validity, uid, c.Host)
	if e := m.Envelope; e != nil {
		if id := strings.Trim(e.MessageID, "<> "); id != "" {
			in.MessageID = id
		}
		in.Subject = truncateRunes(e.Subject, 255)
		if len(e.From) > 0 {
			in.FromAddress = strings.ToLower(e.From[0].Addr())
		}
		var recipients []string
		for _, a := range append(append([]imap.Address{}, e.To...), e.Cc...) {
			recipients = append(recipients, strings.ToLower(a.Addr()))
		}
		if p, _, ok, err := s.deskForEmail(ctx, recipients); err != nil {
			return err
		} else if ok {
			in.ProjectID = &p.ID
		}
	}
	_, err := s.Q.InsertInboundEmail(ctx, in)
	if err != nil && !db.IsNoRows(err) {
		return err
	}
	return nil
}

// mailboxStatus reports the IMAP mailbox's last poll, if one ran.
func (s *Service) mailboxStatus(ctx context.Context) (dbq.InboundMailboxStatus, bool, error) {
	st, err := s.Q.GetMailboxStatus(ctx)
	if db.IsNoRows(err) {
		return st, false, nil
	}
	return st, err == nil, err
}
