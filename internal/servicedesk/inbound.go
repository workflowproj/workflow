package servicedesk

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	netmail "net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/workflowproj/workflow/internal/api"
	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/db"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/inbound"
	"github.com/workflowproj/workflow/internal/jobs"
	"github.com/workflowproj/workflow/internal/tracker"
)

// Email to the service desk. A mail service posts each message to the inbound webhook (or the
// IMAP poller fetches it); it is stored once (by Message-ID) and a job decides what it is:
//
//   - a reply to a request: matched by the signed Message-ID of the desk's email it answers,
//     the issue's thread reference, or (with a trusted DMARC pass) "[KEY-1]" in the subject. Its
//     new text is added as a reply from the customer, as in the help centre;
//   - otherwise a new request of the desk's email request type, from a customer of the desk;
//   - or nothing: auto-replies, bounces and the desk's own email are ignored, so the desk never
//     answers a machine, and email it can't take is rejected with the reason.
//
// What happened to each email is listed in the desk's settings ("Recent emails").

// InboundEmailPath is where a mail service posts email for the desks (on WFM_HOOKS_PUBLIC_URL;
// see docs/deployment.md, "Incoming email").
const InboundEmailPath = "/hooks/email/inbound"

// InboundEmailURL is the full address of InboundEmailPath.
func (s *Service) InboundEmailURL() string { return s.Cfg.HooksPublicURL + InboundEmailPath }

// Inbound email limits.
const (
	// perSenderPerHour: emails one sender may send one desk in an hour.
	perSenderPerHour = 20
	// newCustomersPerHour: accounts a desk open to anyone creates from email in an hour.
	newCustomersPerHour = 10
	keepEmailContent    = 30 * 24 * time.Hour
	keepEmailRecord     = 90 * 24 * time.Hour
)

// ReceiveEmail stores a message and queues it to be processed. via is "webhook" or "imap";
// envelope is the recipient the delivering service reported (may be empty). It reports false
// when the message was stored already.
func (s *Service) ReceiveEmail(ctx context.Context, raw []byte, via, envelope string) (bool, error) {
	in := dbq.InsertInboundEmailParams{ReceivedVia: via, Size: int32(min(len(raw), 1<<31-1)), Raw: raw, Status: "pending"}
	if envelope = strings.TrimSpace(envelope); envelope != "" {
		in.EnvelopeTo = &envelope
	}
	m, err := inbound.Parse(raw)
	if err != nil {
		// Kept, unprocessed, so the desk's admins can see that something arrived.
		reason := "The message could not be read."
		in.Status, in.Reason = "rejected", &reason
		in.MessageID = "unreadable-" + uuid.NewString()
	} else {
		in.MessageID, in.FromAddress, in.Subject = m.MessageID, m.From.Email, truncateRunes(m.Subject, 255)
	}
	stored := false
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx, q *dbq.Queries) error {
		id, err := q.InsertInboundEmail(ctx, in)
		if db.IsNoRows(err) {
			return nil // a message seen before (a provider retrying, or a forward)
		}
		if err != nil {
			return err
		}
		stored = true
		if in.Status != "pending" || s.Jobs == nil {
			return nil
		}
		_, err = s.Jobs.InsertTx(ctx, tx, jobs.InboundEmail{ID: id}, nil)
		return err
	})
	return stored, err
}

// errHandled stops a transaction whose email another execution handled meanwhile.
var errHandled = errors.New("inbound email handled already")

// outcome is what became of an email.
type outcome struct {
	status, outcome, reason string
	project                 *uuid.UUID
	issue, comment          *uuid.UUID
	newCustomer             bool
}

func (o outcome) params(id int64) dbq.FinishInboundEmailParams {
	p := dbq.FinishInboundEmailParams{ID: id, Status: o.status, ProjectID: o.project, IssueID: o.issue, CommentID: o.comment, NewCustomer: o.newCustomer}
	if o.outcome != "" {
		p.Outcome = &o.outcome
	}
	if o.reason != "" {
		p.Reason = &o.reason
	}
	return p
}

func ignored(p *dbq.Project, reason string) outcome {
	o := outcome{status: "ignored", reason: reason}
	if p != nil {
		o.project = &p.ID
	}
	return o
}

func rejected(p *dbq.Project, reason string) outcome {
	o := outcome{status: "rejected", reason: reason}
	if p != nil {
		o.project = &p.ID
	}
	return o
}

// ProcessEmail turns a stored email into a request or a reply, or records why not. It acts at
// most once per email: the email is marked handled in the same transaction as the request or
// reply it adds.
func (s *Service) ProcessEmail(ctx context.Context, args jobs.InboundEmail) error {
	row, err := s.Q.GetInboundEmail(ctx, args.ID)
	if err != nil {
		if db.IsNoRows(err) {
			return nil
		}
		return err
	}
	if row.Status != "pending" {
		return nil
	}
	o, files, err := s.handleEmail(ctx, row)
	if errors.Is(err, errHandled) {
		return nil
	}
	if err != nil {
		return err
	}
	if o.status != "processed" {
		if _, err := s.Q.FinishInboundEmail(ctx, o.params(row.ID)); err != nil {
			return err
		}
		s.Log.Info("inbound email not added", "email", row.ID, "status", o.status, "reason", o.reason)
		return nil
	}
	// Files follow the request or reply they came with.
	if files != nil {
		files()
	}
	return nil
}

// handleEmail decides what an email is and acts on it. A processed outcome has been recorded
// already (with the request or reply); files, when set, adds the email's attachments.
func (s *Service) handleEmail(ctx context.Context, row dbq.InboundEmail) (outcome, func(), error) {
	m, err := inbound.Parse(row.Raw)
	if err != nil {
		return rejected(nil, "The message could not be read."), nil, nil
	}
	envelope := ""
	if row.EnvelopeTo != nil {
		envelope = *row.EnvelopeTo
	}
	p, d, found, err := s.deskForEmail(ctx, m.Recipients(envelope))
	if err != nil {
		return outcome{}, nil, err
	}
	var desk *dbq.Project
	if found {
		desk = &p // so the desk's admins see what became of it, ignored or not
	}
	if auto, why := m.Automated(); auto {
		return ignored(desk, "Sent automatically ("+why+")."), nil, nil
	}
	if s.ownAddress(ctx, m.From.Email) {
		return ignored(desk, "Sent from a service desk's own address."), nil, nil
	}
	if !found {
		return rejected(nil, "No service desk has the address it was sent to."), nil, nil
	}
	if p.ArchivedAt != nil {
		return rejected(&p, "The desk is closed."), nil, nil
	}
	recent, err := s.Q.CountRecentInboundFrom(ctx, dbq.CountRecentInboundFromParams{ProjectID: &p.ID, FromAddress: m.From.Email, Since: s.Now().Add(-time.Hour)})
	if err != nil {
		return outcome{}, nil, err
	}
	if recent >= perSenderPerHour {
		return rejected(&p, fmt.Sprintf("More than %d emails from this sender in an hour.", perSenderPerHour)), nil, nil
	}
	if issue, ok, err := s.matchRequest(ctx, m, p); err != nil {
		return outcome{}, nil, err
	} else if ok {
		return s.emailReply(ctx, row, m, p, issue)
	}
	return s.emailRequest(ctx, row, m, p, d)
}

// ownAddress: our From address, or any desk's address (another desk's notification, say).
func (s *Service) ownAddress(ctx context.Context, from string) bool {
	if s.ownFrom(from) {
		return true
	}
	desks, err := s.Q.ListServiceDeskEmailAddresses(ctx)
	if err != nil {
		return false
	}
	for _, d := range desks {
		if strings.EqualFold(d, from) {
			return true
		}
	}
	return false
}

// deskForEmail finds the desk an email was sent to: the first recipient that is a desk's address.
func (s *Service) deskForEmail(ctx context.Context, recipients []string) (dbq.Project, dbq.ServiceDesk, bool, error) {
	for _, r := range recipients {
		d, err := s.Q.GetServiceDeskByEmail(ctx, r)
		if db.IsNoRows(err) {
			continue
		}
		if err != nil {
			return dbq.Project{}, d, false, err
		}
		p, err := s.Q.GetProject(ctx, d.ProjectID)
		if err != nil {
			return p, d, false, err
		}
		return p, d, true, nil
	}
	return dbq.Project{}, dbq.ServiceDesk{}, false, nil
}

var subjectKey = regexp.MustCompile(`\[([A-Z][A-Z0-9_]*-\d+)\]`)

// matchRequest finds the request an email answers, in the desk it was sent to: by the signed
// Message-ID of the desk's email it replies to, by the thread reference every email about an
// issue carries, or, when a trusted mail server says the sender passed DMARC, by "[KEY-1]" in
// the subject.
func (s *Service) matchRequest(ctx context.Context, m *inbound.Message, p dbq.Project) (dbq.Issue, bool, error) {
	inDesk := func(id uuid.UUID) (dbq.Issue, bool, error) {
		i, err := s.Q.GetIssue(ctx, id)
		if db.IsNoRows(err) {
			return i, false, nil
		}
		return i, err == nil && i.ProjectID == p.ID, err
	}
	refs := append(append([]string{}, m.InReplyTo...), m.References...)
	for _, ref := range refs {
		if issueID, _, ok := s.Notify.VerifyReplyID(ref); ok {
			if i, ok, err := inDesk(issueID); ok || err != nil {
				return i, ok, err
			}
		}
	}
	for _, ref := range refs {
		if issueID, ok := s.Notify.ThreadIssue(ref); ok {
			if i, ok, err := inDesk(issueID); ok || err != nil {
				return i, ok, err
			}
		}
	}
	if key := subjectKey.FindStringSubmatch(m.Subject); key != nil && m.DMARCPass(s.Cfg.InboundEmail.AuthservID) {
		i, err := s.Tracker.ResolveIssue(ctx, s.Q, key[1])
		if err == nil && i.ProjectID == p.ID {
			return i, true, nil
		}
	}
	return dbq.Issue{}, false, nil
}

// sender is the person an email is from, with their organisation role; ok is false when no
// account has the address.
func (s *Service) sender(ctx context.Context, email string) (dbq.User, string, bool, error) {
	u, err := s.Q.GetUserByEmail(ctx, email)
	if db.IsNoRows(err) {
		return u, "", false, nil
	}
	if err != nil {
		return u, "", false, err
	}
	role, err := s.Tracker.EffectiveOrgRole(ctx, u)
	return u, role, true, err
}

// emailReply adds an email's new text to the request it answers, as a reply from the customer.
func (s *Service) emailReply(ctx context.Context, row dbq.InboundEmail, m *inbound.Message, p dbq.Project, issue dbq.Issue) (outcome, func(), error) {
	key := tracker.IssueKey(p, issue)
	u, role, ok, err := s.sender(ctx, m.From.Email)
	if err != nil {
		return outcome{}, nil, err
	}
	if !ok || !u.Active || u.DeletedAt != nil {
		return rejected(&p, fmt.Sprintf("A reply to %s from someone who isn't on the request.", key)), nil, nil
	}
	if role != authz.OrgCustomer {
		if access, err := s.Tracker.Authz.Access(ctx, authz.UserActor(u, role), p); err != nil {
			return outcome{}, nil, err
		} else if access.CanBrowse() {
			return rejected(&p, fmt.Sprintf("A reply to %s from one of the desk's agents: agents reply in Workflow.", key)), nil, nil
		}
	}
	r, err := s.requestFor(ctx, authz.PortalActor(u, p.ID), issue.ID.String())
	if err != nil {
		if apperr.IsNotFound(err) {
			return rejected(&p, fmt.Sprintf("A reply to %s from someone who isn't on the request.", key)), nil, nil
		}
		return outcome{}, nil, err
	}
	if r.role == "approver" {
		return rejected(&p, fmt.Sprintf("A reply to %s from an approver: approvers decide in the help centre.", key)), nil, nil
	}
	body := inbound.EscapeMarkdown(inbound.StripQuoted(m.Text))
	if body == "" {
		if len(m.Attachments) == 0 {
			return ignored(&p, fmt.Sprintf("A reply to %s with nothing new in it.", key)), nil, nil
		}
		body = "Files sent by email."
	}
	o := outcome{status: "processed", outcome: "reply", project: &p.ID, issue: &issue.ID}
	_, err = s.addReply(ctx, r, truncateRunes(body, 50000), "email", func(ctx context.Context, tx pgx.Tx, q *dbq.Queries, c dbq.Comment) error {
		o.comment = &c.ID
		return finishOnce(ctx, q, o.params(row.ID))
	})
	if err != nil {
		if e, ok := apperr.As(err); ok && !errors.Is(err, errHandled) {
			return rejected(&p, sentence(e.Message)), nil, nil
		}
		return o, nil, err
	}
	return o, s.attachLater(r.user, p, issue, m.Attachments), nil
}

// emailRequest raises a new request from an email.
func (s *Service) emailRequest(ctx context.Context, row dbq.InboundEmail, m *inbound.Message, p dbq.Project, d dbq.ServiceDesk) (outcome, func(), error) {
	if d.EmailRequestTypeID == nil {
		return rejected(&p, "The desk doesn't take new requests by email: choose a request type in its email settings."), nil, nil
	}
	rt, err := s.Q.GetRequestType(ctx, *d.EmailRequestTypeID)
	if err != nil {
		return outcome{}, nil, err
	}
	it, err := s.Q.GetIssueType(ctx, rt.IssueTypeID)
	if err != nil {
		return outcome{}, nil, err
	}
	u, role, ok, err := s.sender(ctx, m.From.Email)
	if err != nil {
		return outcome{}, nil, err
	}
	o := outcome{status: "processed", outcome: "request", project: &p.ID}
	if !ok {
		if d.EmailSenders != "anyone" {
			return rejected(&p, "The sender isn't a customer of the desk."), nil, nil
		}
		if s.ssoDomain(m.From.Email) {
			return rejected(&p, "The sender's address is at a domain that signs in with single sign-on."), nil, nil
		}
		made, err := s.Q.CountRecentNewCustomers(ctx, dbq.CountRecentNewCustomersParams{ProjectID: &p.ID, Since: s.Now().Add(-time.Hour)})
		if err != nil {
			return outcome{}, nil, err
		}
		if made >= newCustomersPerHour {
			return rejected(&p, fmt.Sprintf("More than %d new customers by email in an hour.", newCustomersPerHour)), nil, nil
		}
		u, role, o.newCustomer = dbq.User{Kind: "human", Email: m.From.Email, DisplayName: senderName(m.From), OrgRole: authz.OrgCustomer, Active: true}, authz.OrgCustomer, true
	} else {
		if !u.Active || u.DeletedAt != nil {
			return rejected(&p, "The sender's account is deactivated."), nil, nil
		}
		raise, err := s.canRaise(ctx, u, role, p, d)
		if err != nil {
			return outcome{}, nil, err
		}
		if !raise {
			return rejected(&p, "The sender can't raise requests in this desk."), nil, nil
		}
	}

	defs, err := s.Q.ListFieldDefinitions(ctx)
	if err != nil {
		return outcome{}, nil, err
	}
	fields, _ := resolveForm(defs, p, it, decodeForm(rt.Form), false)
	summary := strings.TrimSpace(truncateRunes(inbound.CleanSubject(m.Subject), 255))
	if summary == "" {
		summary = rt.Name
	}
	description := truncateRunes(inbound.EscapeMarkdown(m.Text), 50000)
	if description == "" {
		description = "Sent by email with no message."
	}
	values := map[string]any{}
	for k, v := range map[string]any{"summary": summary, "description": description} {
		if hasField(fields, k) {
			values[k] = v
		}
	}
	issueIn, err := formValues(fields, rt, values)
	if err != nil {
		msg := err.Error()
		if e, ok := apperr.As(err); ok {
			msg = e.Message
		}
		return rejected(&p, "The email request type's form asks for more than an email has: "+sentence(msg)), nil, nil
	}
	issueIn.Summary, issueIn.Description = summary, description
	if o.newCustomer {
		// The account is made in a transaction of its own, then the request: a failure in between
		// leaves a customer with no request, and the email is tried again (finding the account).
		if u, err = s.emailCustomer(ctx, p, u); err != nil {
			return outcome{}, nil, err
		}
	}
	issue, err := s.createRequest(ctx, u, p, rt, it, issueIn, "email", func(ctx context.Context, tx pgx.Tx, q *dbq.Queries, issue dbq.Issue) error {
		o.issue = &issue.ID
		return finishOnce(ctx, q, o.params(row.ID))
	})
	if err != nil {
		if e, ok := apperr.As(err); ok && !errors.Is(err, errHandled) {
			return rejected(&p, sentence(e.Message)), nil, nil
		}
		return o, nil, err
	}
	return o, s.attachLater(u, p, issue, m.Attachments), nil
}

// emailCustomer creates a customer account for an unknown sender and puts them on the desk's
// customer list. They aren't sent an invitation: the "request received" email links to the
// help centre.
func (s *Service) emailCustomer(ctx context.Context, p dbq.Project, u dbq.User) (dbq.User, error) {
	err := s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		var err error
		if u, err = q.CreateUser(ctx, dbq.CreateUserParams{
			Kind: "human", Email: u.Email, Username: u.Email, DisplayName: u.DisplayName, OrgRole: authz.OrgCustomer, Source: "admin", Active: true,
		}); err != nil {
			return err
		}
		system := authz.SystemActor()
		system.Via = "email"
		tracker.Audit(ctx, q, system, "user.create", "user", u.ID.String(), &p.ID, map[string]any{"email": u.Email, "orgRole": authz.OrgCustomer, "serviceDesk": p.Key, "via": "email"})
		return q.AddServiceCustomer(ctx, dbq.AddServiceCustomerParams{ProjectID: p.ID, UserID: u.ID})
	})
	return u, err
}

// attachLater returns a function adding an email's attachments to its request as the customer
// (files customers can see). A file the request can't take (too large, say) is left out.
func (s *Service) attachLater(u dbq.User, p dbq.Project, issue dbq.Issue, files []inbound.Attachment) func() {
	if len(files) == 0 {
		return nil
	}
	return func() {
		actor := authz.PortalActor(u, p.ID)
		actor.Via = "email"
		for _, f := range files {
			ctype := f.ContentType
			if ctype == "" {
				ctype = "application/octet-stream"
			}
			// A context of its own: the files are added even when the job's time runs short.
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			_, err := s.Tracker.Attach(ctx, actor, issue.ID.String(), f.Filename, ctype, int64(len(f.Data)), bytes.NewReader(f.Data))
			cancel()
			if err != nil {
				s.Log.Warn("an emailed file was not attached", "issue", issue.ID, "file", f.Filename, "error", err)
			}
		}
	}
}

// finishOnce records a processed email inside the transaction adding its request or reply;
// errHandled rolls that back when another execution got there first.
func finishOnce(ctx context.Context, q *dbq.Queries, p dbq.FinishInboundEmailParams) error {
	n, err := q.FinishInboundEmail(ctx, p)
	if err != nil {
		return err
	}
	if n == 0 {
		return errHandled
	}
	return nil
}

// ssoDomain reports whether an address is at a domain whose people sign in with single sign-on:
// they get accounts by signing in, not from an email.
func (s *Service) ssoDomain(email string) bool {
	_, domain, _ := strings.Cut(email, "@")
	for _, p := range s.Cfg.OIDCProviders {
		for _, d := range p.AllowedDomains {
			if strings.EqualFold(d, domain) {
				return true
			}
		}
	}
	return false
}

// PruneEmail forgets old email: its content after 30 days, the record of it after 90.
func (s *Service) PruneEmail(ctx context.Context) error {
	now := s.Now()
	if err := s.Q.ClearInboundEmailContent(ctx, now.Add(-keepEmailContent)); err != nil {
		return err
	}
	return s.Q.DeleteInboundEmails(ctx, now.Add(-keepEmailRecord))
}

func senderName(a inbound.Address) string {
	if a.Name != "" {
		return truncateRunes(a.Name, 100)
	}
	local, _, _ := strings.Cut(a.Email, "@")
	return local
}

func hasField(fields []resolvedField, name string) bool {
	for _, f := range fields {
		if f.Field == name {
			return true
		}
	}
	return false
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// sentence capitalises a message and ends it with a full stop.
func sentence(m string) string {
	m = strings.TrimSpace(m)
	if m == "" {
		return m
	}
	m = strings.ToUpper(m[:1]) + m[1:]
	if !strings.HasSuffix(m, ".") {
		m += "."
	}
	return m
}

// emailSettings shows a desk's email settings.
func (s *Service) emailSettings(ctx context.Context, d dbq.ServiceDesk) (api.ServiceDeskEmail, error) {
	in := s.Cfg.InboundEmail
	out := api.ServiceDeskEmail{Address: d.EmailAddress, Senders: api.EmailSenders(d.EmailSenders), Receiving: in.Configured()}
	if in.Webhook() {
		u := s.InboundEmailURL()
		out.WebhookUrl = &u
	}
	if in.IMAP.Host != "" {
		out.Mailbox = &in.IMAP.Username
	}
	if d.EmailRequestTypeID != nil {
		rt, err := s.Q.GetRequestType(ctx, *d.EmailRequestTypeID)
		if err != nil && !db.IsNoRows(err) {
			return out, err
		}
		if err == nil {
			out.RequestType = &api.RequestTypeRef{Id: rt.ID, Name: rt.Name, Icon: rt.Icon}
		}
	}
	return out, nil
}

// emailPatch works out a desk's new email settings, checking them.
func (s *Service) emailPatch(ctx context.Context, p dbq.Project, d dbq.ServiceDesk, in api.ServiceDeskPatch) (dbq.UpdateServiceDeskEmailParams, error) {
	out := dbq.UpdateServiceDeskEmailParams{ProjectID: p.ID, EmailAddress: d.EmailAddress, EmailRequestTypeID: d.EmailRequestTypeID, EmailSenders: d.EmailSenders}
	if in.EmailAddress != nil {
		out.EmailAddress = nil
		if raw := strings.TrimSpace(*in.EmailAddress); raw != "" {
			a, err := netmail.ParseAddress(raw)
			if err != nil || a.Name != "" || !strings.Contains(a.Address, "@") || len(a.Address) > 254 {
				return out, apperr.Invalid("emailAddress", "enter an email address, like help@example.com")
			}
			addr := strings.ToLower(a.Address)
			if s.ownFrom(addr) {
				return out, apperr.Invalid("emailAddress", "%s is the address Workflow sends email from: give the desk an address of its own", addr)
			}
			if other, err := s.Q.GetServiceDeskByEmail(ctx, addr); err == nil && other.ProjectID != p.ID {
				return out, apperr.Conflict("email_address_taken", "%s is another service desk's address", addr)
			} else if err != nil && !db.IsNoRows(err) {
				return out, err
			}
			if _, err := s.Q.GetUserByEmail(ctx, addr); err == nil {
				return out, apperr.Invalid("emailAddress", "%s is a person's address in Workflow: give the desk an address of its own", addr)
			} else if !db.IsNoRows(err) {
				return out, err
			}
			out.EmailAddress = &addr
		}
	}
	if in.EmailRequestTypeId != nil {
		out.EmailRequestTypeID = nil
		if raw := strings.TrimSpace(*in.EmailRequestTypeId); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				return out, apperr.Invalid("emailRequestTypeId", "not one of this desk's request types")
			}
			rt, err := s.Q.GetRequestType(ctx, id)
			if db.IsNoRows(err) || (err == nil && rt.ProjectID != p.ID) {
				return out, apperr.Invalid("emailRequestTypeId", "not one of this desk's request types")
			} else if err != nil {
				return out, err
			}
			for _, f := range decodeForm(rt.Form) {
				if f.Required && f.Field != "summary" && f.Field != "description" {
					return out, apperr.Invalid("emailRequestTypeId", "%s asks for %s, which an email can't give: choose a request type whose form only requires a summary and a description",
						rt.Name, strings.ToLower(cmp.Or(f.Label, systemLabels[f.Field], f.Field)))
				}
			}
			out.EmailRequestTypeID = &rt.ID
		}
	}
	if in.EmailSenders != nil {
		if !in.EmailSenders.Valid() {
			return out, apperr.Invalid("emailSenders", "senders are customers or anyone")
		}
		out.EmailSenders = string(*in.EmailSenders)
	}
	return out, nil
}

// ownFrom reports whether an address is the one Workflow sends email from.
func (s *Service) ownFrom(addr string) bool {
	a, err := netmail.ParseAddress(s.Cfg.SMTP.From)
	return err == nil && strings.EqualFold(a.Address, addr)
}

// Emails lists the last emails to a desk and what became of them (project admins).
func (s *Service) Emails(ctx context.Context, actor *authz.Actor, ref string) ([]api.InboundEmail, error) {
	p, _, _, err := s.desk(ctx, actor, ref, authz.ProjectAdmin)
	if err != nil {
		return nil, err
	}
	rows, err := s.Q.ListInboundEmails(ctx, &p.ID)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for _, r := range rows {
		if r.IssueID != nil {
			ids = append(ids, *r.IssueID)
		}
	}
	keys := map[uuid.UUID]string{}
	if len(ids) > 0 {
		issues, err := s.Q.GetIssuesByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, i := range issues {
			keys[i.ID] = tracker.IssueKey(p, i)
		}
	}
	out := make([]api.InboundEmail, 0, len(rows))
	for _, r := range rows {
		e := api.InboundEmail{
			Id: r.ID, ReceivedVia: api.InboundEmailReceivedVia(r.ReceivedVia), From: r.FromAddress, Subject: r.Subject, Size: int(r.Size),
			Status: api.InboundEmailStatus(r.Status), Reason: r.Reason, ReceivedAt: r.ReceivedAt, ProcessedAt: r.ProcessedAt,
		}
		if r.Outcome != nil {
			o := api.InboundEmailOutcome(*r.Outcome)
			e.Outcome = &o
		}
		if r.IssueID != nil {
			if k, ok := keys[*r.IssueID]; ok {
				e.IssueKey = &k
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// IncomingStatus reports how email reaches the desks (organisation admins).
func (s *Service) IncomingStatus(ctx context.Context) (api.IncomingEmailStatus, error) {
	c := s.Cfg.InboundEmail
	out := api.IncomingEmailStatus{Receiving: c.Configured(), Webhook: c.Webhook(), WebhookUrl: s.InboundEmailURL(), MaxSizeMb: int(c.MaxBytes >> 20)}
	if c.AuthservID != "" {
		out.TrustedAuthservId = &c.AuthservID
	}
	if m := c.IMAP; m.Host != "" {
		box := &api.IncomingMailbox{
			Host: m.Host, Port: m.Port, Tls: api.IncomingMailboxTls(m.TLS), Username: m.Username, Folder: m.Folder,
			MarkRead: m.MarkRead, PollIntervalSeconds: int(m.PollInterval.Seconds()),
		}
		if !m.MarkRead {
			box.ProcessedFolder = &m.ProcessedFolder
		}
		st, ok, err := s.mailboxStatus(ctx)
		if err != nil {
			return out, err
		}
		if ok {
			fetched := int(st.LastFetched)
			box.LastPollAt, box.LastSuccessAt, box.LastError, box.LastFetched = &st.LastPollAt, st.LastSuccessAt, st.LastError, &fetched
		}
		out.Mailbox = box
	}
	desks, err := s.Q.ListServiceDeskEmailAddresses(ctx)
	if err != nil {
		return out, err
	}
	out.Desks = len(desks)
	if at, err := s.Q.LatestInboundEmail(ctx); err == nil {
		out.LastReceivedAt = &at
	} else if !db.IsNoRows(err) {
		return out, err
	}
	return out, nil
}
