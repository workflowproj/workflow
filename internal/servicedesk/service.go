// Package servicedesk turns service projects (the "service" project template) into a help desk:
// a customer portal where people raise requests through request types' forms and follow them,
// replies to customers kept apart from internal notes, agents' queues, SLA clocks measured in
// business-hours calendars, approvals, and emails to customers and approvers.
//
// Customers (organisation role "customer") hold no project permissions (see authz), so the agent
// UI and API refuse them. Everything they do goes through this package: it checks that they may
// raise requests in the project, or may see the request (they reported it, it is shared with
// them, or they are asked to approve it), and only then acts for them with a portal actor limited
// to that project. What it returns to them never includes internal notes, agents' attachments or
// history. A request the portal does not know (or one the caller may not see) is "not found".
package servicedesk

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/workflowproj/workflow/internal/api"
	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/config"
	"github.com/workflowproj/workflow/internal/db"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/identity/local"
	"github.com/workflowproj/workflow/internal/jobs"
	"github.com/workflowproj/workflow/internal/notify"
	"github.com/workflowproj/workflow/internal/tracker"
)

type Service struct {
	Pool    *pgxpool.Pool
	Q       *dbq.Queries
	Tracker *tracker.Service
	Notify  *notify.Service
	Local   *local.Service
	Jobs    jobs.Enqueuer
	Cfg     *config.Config
	Log     *slog.Logger
	Now     func() time.Time
}

func New(pool *pgxpool.Pool, tr *tracker.Service, nt *notify.Service, loc *local.Service, enq jobs.Enqueuer, cfg *config.Config, log *slog.Logger) *Service {
	return &Service{Pool: pool, Q: dbq.New(pool), Tracker: tr, Notify: nt, Local: loc, Jobs: enq, Cfg: cfg, Log: log, Now: time.Now}
}

func (s *Service) tx(ctx context.Context, fn func(tx pgx.Tx, q *dbq.Queries) error) error {
	return db.Tx(ctx, s.Pool, fn)
}

// Statuses the service desk relies on by name (they come with the service template).
const (
	statusWaitingForSupport  = "Waiting for support"
	statusWaitingForCustomer = "Waiting for customer"
	// The same status in desks whose people are not customers (the HR and general starters).
	statusWaitingForRequester = "Waiting for requester"
	statusPendingApproval     = "Pending approval"
)

// waitingForRequester reports the status in which a request waits for the person who raised it.
func waitingForRequester(status string) bool {
	return strings.EqualFold(status, statusWaitingForCustomer) || strings.EqualFold(status, statusWaitingForRequester)
}

// desk loads a service project for an agent who holds perm in it.
func (s *Service) desk(ctx context.Context, actor *authz.Actor, ref string, perm authz.Permission) (dbq.Project, dbq.ServiceDesk, authz.Access, error) {
	p, access, err := s.Tracker.ProjectFor(ctx, actor, ref, perm)
	if err != nil {
		return p, dbq.ServiceDesk{}, access, err
	}
	if !tracker.IsServiceProject(p) {
		return p, dbq.ServiceDesk{}, access, apperr.NotFound("service desk")
	}
	d, err := s.Q.GetServiceDesk(ctx, p.ID)
	if err != nil {
		return p, d, access, apperr.NotFound("service desk")
	}
	return p, d, access, nil
}

// PortalURL is the portal home of a desk.
func (s *Service) PortalURL(p dbq.Project) string { return s.Cfg.PublicURL + "/portal/" + p.Key }

// RequestURL opens a request in the portal.
func (s *Service) RequestURL(key string) string { return s.Cfg.PublicURL + "/portal/requests/" + key }

// ---------------------------------------------------------------------------
// Settings

func (s *Service) deskView(ctx context.Context, p dbq.Project, d dbq.ServiceDesk) (api.ServiceDesk, error) {
	n, err := s.Q.CountServiceCustomers(ctx, p.ID)
	if err != nil {
		return api.ServiceDesk{}, err
	}
	notes, err := s.releaseNotesProjects(ctx, s.Q, p.ID)
	if err != nil {
		return api.ServiceDesk{}, err
	}
	email, err := s.emailSettings(ctx, d)
	if err != nil {
		return api.ServiceDesk{}, err
	}
	return api.ServiceDesk{
		ProjectKey: p.Key, PortalName: d.PortalName, PortalHeading: d.PortalHeading, PortalDescription: d.PortalDescription,
		PortalAccess: api.PortalAccess(d.PortalAccess), SelfSignup: d.SelfSignup, PortalUrl: s.PortalURL(p),
		CustomerCount: int(n), OpenProject: p.OpenRoleID != nil, ReleaseNotesProjects: notes, Email: email,
		RequesterTerm: api.RequesterTerm(d.RequesterTerm),
	}, nil
}

// Desk returns a service project's portal settings (agents).
func (s *Service) Desk(ctx context.Context, actor *authz.Actor, ref string) (api.ServiceDesk, error) {
	p, d, _, err := s.desk(ctx, actor, ref, authz.ProjectBrowse)
	if err != nil {
		return api.ServiceDesk{}, err
	}
	return s.deskView(ctx, p, d)
}

// UpdateDesk changes the portal settings (project admins).
func (s *Service) UpdateDesk(ctx context.Context, actor *authz.Actor, ref string, in api.ServiceDeskPatch) (api.ServiceDesk, error) {
	p, d, _, err := s.desk(ctx, actor, ref, authz.ProjectAdmin)
	if err != nil {
		return api.ServiceDesk{}, err
	}
	params := dbq.UpdateServiceDeskParams{ProjectID: p.ID, PortalName: d.PortalName, PortalDescription: d.PortalDescription, PortalAccess: d.PortalAccess, SelfSignup: d.SelfSignup, RequesterTerm: d.RequesterTerm, PortalHeading: d.PortalHeading}
	if in.PortalHeading != nil {
		params.PortalHeading = strings.Join(strings.Fields(*in.PortalHeading), " ")
	}
	if in.PortalName != nil {
		if params.PortalName = strings.TrimSpace(*in.PortalName); params.PortalName == "" {
			return api.ServiceDesk{}, apperr.Invalid("portalName", "the portal needs a name")
		}
	}
	if in.PortalDescription != nil {
		params.PortalDescription = strings.TrimSpace(*in.PortalDescription)
	}
	if in.PortalAccess != nil {
		if !in.PortalAccess.Valid() {
			return api.ServiceDesk{}, apperr.Invalid("portalAccess", "portal access is customers or organisation")
		}
		params.PortalAccess = string(*in.PortalAccess)
	}
	if in.SelfSignup != nil {
		params.SelfSignup = *in.SelfSignup
	}
	if in.RequesterTerm != nil {
		if !in.RequesterTerm.Valid() {
			return api.ServiceDesk{}, apperr.Invalid("requesterTerm", "the wording is customer, employee, colleague, client or requester")
		}
		params.RequesterTerm = string(*in.RequesterTerm)
	}
	email, err := s.emailPatch(ctx, p, d, in)
	if err != nil {
		return api.ServiceDesk{}, err
	}
	// The email settings first: another desk taking the address meanwhile then changes nothing.
	if _, err = s.Q.UpdateServiceDeskEmail(ctx, email); err != nil {
		if db.IsUniqueViolation(err) {
			return api.ServiceDesk{}, apperr.Conflict("email_address_taken", "%s is another service desk's address", *email.EmailAddress)
		}
		return api.ServiceDesk{}, err
	}
	if in.ReleaseNotesProjectKeys != nil {
		if err := s.setReleaseNotesProjects(ctx, actor, p, *in.ReleaseNotesProjectKeys); err != nil {
			return api.ServiceDesk{}, err
		}
	}
	if d, err = s.Q.UpdateServiceDesk(ctx, params); err != nil {
		return api.ServiceDesk{}, err
	}
	audit := map[string]any{"portalName": d.PortalName, "portalAccess": d.PortalAccess, "selfSignup": d.SelfSignup, "requesterTerm": d.RequesterTerm}
	if in.ReleaseNotesProjectKeys != nil {
		audit["releaseNotesProjects"] = *in.ReleaseNotesProjectKeys
	}
	if in.EmailAddress != nil || in.EmailRequestTypeId != nil || in.EmailSenders != nil {
		audit["emailAddress"], audit["emailSenders"] = d.EmailAddress, d.EmailSenders
		audit["emailRequestTypeId"] = d.EmailRequestTypeID
	}
	tracker.Audit(ctx, s.Q, actor, "service_desk.update", "project", p.ID.String(), &p.ID, audit)
	return s.deskView(ctx, p, d)
}

// ---------------------------------------------------------------------------
// A new service project

// ProjectCreated sets up a project created from the service template, in its transaction
// (tracker.AfterCreateProject): the portal, and its starter's request types, SLAs and queues.
func (s *Service) ProjectCreated(ctx context.Context, _ pgx.Tx, q *dbq.Queries, actor *authz.Actor, p dbq.Project, in tracker.ProjectInput) error {
	if !tracker.IsServiceProject(p) {
		return nil
	}
	st, ok := starters[in.DeskStarter]
	if !ok {
		st = starters[tracker.StarterIT]
	}
	if _, err := q.CreateServiceDesk(ctx, dbq.CreateServiceDeskParams{
		ProjectID: p.ID, PortalName: p.Name, PortalDescription: fmt.Sprintf(st.description, p.Name), RequesterTerm: st.term,
	}); err != nil {
		return err
	}
	types, err := q.ListIssueTypes(ctx, p.ID)
	if err != nil {
		return err
	}
	typeID := map[string]uuid.UUID{}
	for _, t := range types {
		typeID[t.Key] = t.ID
	}
	for i, rt := range st.requestTypes {
		id, ok := typeID[rt.issueType]
		if !ok {
			continue
		}
		form, err := encodeForm(rt.fields)
		if err != nil {
			return err
		}
		created, err := q.CreateRequestType(ctx, dbq.CreateRequestTypeParams{
			ProjectID: p.ID, Name: rt.name, Description: rt.description, Icon: rt.icon, IssueTypeID: id,
			PortalGroup: rt.group, Position: int32(i), Form: form,
		})
		if err != nil {
			return err
		}
		// A confidential starter type begins with the desk's creator as its only agent (they
		// name the others); a desk made by no particular person leaves it open.
		if uid := actor.UserID(); rt.confidential && uid != nil {
			if _, err := setConfidential(ctx, q, actor, p, created, &confidentialChange{confidential: true, agents: []uuid.UUID{*uid}}); err != nil {
				return err
			}
		}
	}
	if err := s.seedSLAs(ctx, q, p, st.waiting); err != nil {
		return err
	}
	for i, qu := range starterQueues(st.waiting) {
		if _, err := q.CreateQueue(ctx, dbq.CreateQueueParams{ProjectID: p.ID, Name: qu.name, Jql: qu.jql, Position: int32(i)}); err != nil {
			return err
		}
	}
	return nil
}

type starterType struct {
	name, description, icon, group, issueType string
	fields                                    []FormField
	confidential                              bool
}

// starter is what a new desk begins with besides its template (tracker.ServiceStarters):
// the help centre's description (%s is the project's name), the wording, the name of the
// status in which a request waits for its requester, and the request types.
type starter struct {
	description, term, waiting string
	requestTypes               []starterType
}

var starters = map[string]starter{
	tracker.StarterIT: {
		description: "Ask the %s team for help, report a problem or request something new.",
		term:        "customer", waiting: statusWaitingForCustomer,
		requestTypes: []starterType{
			{
				name: "Get IT help", description: "Ask for help with something that isn't working as expected, or a question.", icon: "help", group: "General",
				issueType: "service_request",
				fields: []FormField{
					{Field: "summary", Label: "Summary", Help: "A few words about what you need", Required: true},
					{Field: "description", Label: "Details", Help: "What happened, and what did you expect?"},
				},
			},
			{
				name: "Report a problem", description: "Something is broken or unavailable.", icon: "bug", group: "General", issueType: "incident",
				fields: []FormField{
					{Field: "summary", Label: "What is broken?", Required: true},
					{Field: "description", Label: "Details", Help: "Steps to reproduce, error messages, who is affected"},
					{Field: "priority", Label: "How urgent is it?"},
				},
			},
			{
				name: "Request new hardware", description: "A laptop, a monitor, a phone or other equipment.", icon: "laptop", group: "Requests", issueType: "service_request",
				fields: []FormField{
					{Field: "summary", Label: "What do you need?", Required: true},
					{Field: "description", Label: "Why do you need it?"},
					{Field: "dueDate", Label: "Needed by"},
				},
			},
			{
				name: "Request a change", description: "A change to a system or service you use.", icon: "change", group: "Requests", issueType: "change",
				fields: []FormField{
					{Field: "summary", Label: "Summary", Required: true},
					{Field: "description", Label: "What should change, and why?", Required: true},
				},
			},
		},
	},
	tracker.StarterHR: {
		description: "Ask the %s team a question, tell us about a change, or raise something in confidence.",
		term:        "employee", waiting: statusWaitingForRequester,
		requestTypes: []starterType{
			{
				name: "Ask HR a question", description: "Pay, benefits, policies or anything else you are not sure about.", icon: "question", group: "General",
				issueType: "hr_request",
				fields: []FormField{
					{Field: "summary", Label: "Your question", Required: true},
					{Field: "description", Label: "Details", Help: "Anything that helps us answer"},
				},
			},
			{
				name: "Leave or absence", description: "Ask about or tell us of holiday, sickness, parental or other leave.", icon: "calendar", group: "Time off",
				issueType: "hr_request",
				fields: []FormField{
					{Field: "summary", Label: "What kind of leave?", Help: "For example: parental leave from March", Required: true},
					{Field: "description", Label: "Dates and details"},
					{Field: "dueDate", Label: "First day of leave"},
				},
			},
			{
				name: "Change my details", description: "A new name, address, bank account or emergency contact.", icon: "person", group: "My details",
				issueType: "hr_request",
				fields: []FormField{
					{Field: "summary", Label: "What has changed?", Required: true},
					{Field: "description", Label: "The new details", Help: "Do not put bank details here: we will ask for them securely"},
					{Field: "dueDate", Label: "Effective from"},
				},
			},
			{
				name: "Request a letter", description: "Proof of employment, a reference or a salary confirmation.", icon: "document", group: "My details",
				issueType: "hr_request",
				fields: []FormField{
					{Field: "summary", Label: "Which letter do you need?", Required: true},
					{Field: "description", Label: "Who is it for, and what should it say?"},
					{Field: "dueDate", Label: "Needed by"},
				},
			},
			{
				name: "New starter or leaver", description: "For managers: tell HR about someone joining, moving or leaving.", icon: "people", group: "For managers",
				issueType: "hr_request",
				fields: []FormField{
					{Field: "summary", Label: "Who, and what is happening?", Help: "For example: Sam Lee joins Finance", Required: true},
					{Field: "description", Label: "Role, team, manager and anything they need", Required: true},
					{Field: "dueDate", Label: "Start or leaving date"},
				},
			},
			{
				name: "Raise a concern", description: "Tell HR about a problem at work.", icon: "shield", group: "In confidence",
				issueType: "hr_case", confidential: true,
				fields: []FormField{
					{Field: "summary", Label: "What is it about?", Help: "A few words are enough", Required: true},
					{Field: "description", Label: "What happened?", Help: "Say as much or as little as you want to; we will talk to you before doing anything", Required: true},
				},
			},
		},
	},
	tracker.StarterGeneral: {
		description: "Ask the %s team a question, make a request or report a problem.",
		term:        "requester", waiting: statusWaitingForRequester,
		requestTypes: []starterType{
			{
				name: "Ask a question", description: "Not sure about something? Ask us.", icon: "question", group: "General", issueType: "request",
				fields: []FormField{
					{Field: "summary", Label: "Your question", Required: true},
					{Field: "description", Label: "Details"},
				},
			},
			{
				name: "Make a request", description: "Ask the team to do or provide something.", icon: "help", group: "General", issueType: "request",
				fields: []FormField{
					{Field: "summary", Label: "What do you need?", Required: true},
					{Field: "description", Label: "Details", Help: "What it is for, and anything we should know"},
					{Field: "dueDate", Label: "Needed by"},
				},
			},
			{
				name: "Report a problem", description: "Something is wrong or not working.", icon: "bug", group: "General", issueType: "problem",
				fields: []FormField{
					{Field: "summary", Label: "What is wrong?", Required: true},
					{Field: "description", Label: "Details", Help: "What happened, and who is affected"},
					{Field: "priority", Label: "How urgent is it?"},
				},
			},
		},
	},
}

type queueDef struct{ name, jql string }

// starterQueues are a new desk's queues; waiting is its waiting-for-the-requester status.
func starterQueues(waiting string) []queueDef {
	return []queueDef{
		{"Unassigned", `assignee is EMPTY AND resolution = Unresolved ORDER BY "Time to resolution" ASC, created ASC`},
		{"Assigned to me", `assignee = currentUser() AND resolution = Unresolved ORDER BY "Time to resolution" ASC, created ASC`},
		{waiting, `status = "` + waiting + `" ORDER BY updated ASC`},
		{"SLA at risk", `resolution = Unresolved AND (("Time to first response" < remaining("1h") AND "Time to first response" > remaining("0m")) OR ("Time to resolution" < remaining("2h") AND "Time to resolution" > remaining("0m"))) ORDER BY "Time to resolution" ASC`},
		{"SLA breached", `resolution = Unresolved AND ("Time to first response" = breached() OR "Time to resolution" = breached()) ORDER BY "Time to resolution" ASC`},
		{"All open", `resolution = Unresolved ORDER BY created DESC`},
	}
}
