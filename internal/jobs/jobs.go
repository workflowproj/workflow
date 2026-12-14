// Package jobs declares the background job arguments processed by the worker (River).
// Jobs are enqueued with InsertTx inside the same transaction as the change that caused them,
// which gives the outbox pattern without a separate broker.
package jobs

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// Enqueuer is satisfied by *river.Client[pgx.Tx].
type Enqueuer interface {
	InsertTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
	Insert(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

const (
	QueueDefault = river.QueueDefault
	// QueueSCM isolates webhook processing so bursts do not delay other work.
	QueueSCM = "scm"
	// QueueOutbound holds calls to third parties (outbound webhooks, write-back) that may be slow.
	QueueOutbound = "outbound"
	// QueueInteractive holds work a person is waiting on in Slack: a form must open within three
	// seconds of their click, so nothing slow may queue ahead of it.
	QueueInteractive = "interactive"
)

// DomainEvent fans a tracker change out to automation rules, outbound webhooks and notifications.
type DomainEvent struct {
	Event     string          `json:"event"`
	ProjectID uuid.UUID       `json:"projectId"`
	IssueID   *uuid.UUID      `json:"issueId,omitempty"`
	ActorID   *uuid.UUID      `json:"actorId,omitempty"`
	ActorType string          `json:"actorType"`
	Depth     int             `json:"depth"`
	RuleID    *uuid.UUID      `json:"ruleId,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

func (DomainEvent) Kind() string { return "domain_event" }

// SendEmail delivers one email (see the mail package, which queues these).
type SendEmail struct {
	To      []string          `json:"to"`
	Subject string            `json:"subject"`
	Text    string            `json:"text"`
	HTML    string            `json:"html,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	// Inline are the images the HTML shows by Content-ID (the logo).
	Inline []InlineImage `json:"inline,omitempty"`
}

// InlineImage is an image sent inside an email.
type InlineImage struct {
	CID         string `json:"cid"`
	ContentType string `json:"contentType"`
	Data        []byte `json:"data"`
}

func (SendEmail) Kind() string { return "email_send" }

func (SendEmail) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueOutbound, MaxAttempts: 8}
}

// EmailNotify emails one person what happened on one issue since their last email about it.
// It is scheduled a short window ahead and unique per person, issue and window, so a burst of
// changes becomes one email (see notify.Schedule).
type EmailNotify struct {
	UserID  uuid.UUID `json:"userId"`
	IssueID uuid.UUID `json:"issueId"`
}

func (EmailNotify) Kind() string { return "email_notify" }

// EmailDigests queues a digest for everyone due one (periodic).
type EmailDigests struct{}

func (EmailDigests) Kind() string { return "email_digests" }

// EmailDigest sends one person's daily digest of notifications.
type EmailDigest struct {
	UserID uuid.UUID `json:"userId"`
}

func (EmailDigest) Kind() string { return "email_digest" }

func (EmailDigest) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 5, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateScheduled, rivertype.JobStateRunning, rivertype.JobStateRetryable}}}
}

// ProcessWebhook processes a stored inbound SCM webhook event.
type ProcessWebhook struct {
	EventID uuid.UUID `json:"eventId"`
}

func (ProcessWebhook) Kind() string { return "scm_webhook" }

func (ProcessWebhook) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueSCM, MaxAttempts: 10}
}

// SCMWriteBack comments on a PR/MR that links an issue, or sets a check run / commit status.
type SCMWriteBack struct {
	DevLinkID uuid.UUID `json:"devLinkId"`
	IssueID   uuid.UUID `json:"issueId"`
}

func (SCMWriteBack) Kind() string { return "scm_writeback" }

func (SCMWriteBack) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueOutbound, MaxAttempts: 8}
}

// SCMReconcile lists repositories and recent activity from provider APIs to fill gaps from missed deliveries.
type SCMReconcile struct {
	ConnectionID *uuid.UUID `json:"connectionId,omitempty"`
}

func (SCMReconcile) Kind() string { return "scm_reconcile" }

func (SCMReconcile) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueOutbound, MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateScheduled, rivertype.JobStateRunning}}}
}

// SCMEnsureHook creates a project webhook through the GitLab API (Free tier has no group hooks).
type SCMEnsureHook struct {
	RepositoryID uuid.UUID `json:"repositoryId"`
}

func (SCMEnsureHook) Kind() string { return "scm_ensure_hook" }

func (SCMEnsureHook) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueOutbound, MaxAttempts: 5}
}

// SCMDeployment works out which issues a completed deployment contains (asking the provider for
// the commits since the previous successful deployment to the environment) and raises
// deployment.completed on them. It is idempotent: the issues are worked out once, and the event
// is raised once per outcome, so a status that arrives while a job runs gets a job of its own.
type SCMDeployment struct {
	DeploymentID uuid.UUID `json:"deploymentId"`
}

func (SCMDeployment) Kind() string { return "scm_deployment" }

func (SCMDeployment) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueOutbound, MaxAttempts: 6}
}

// WorkflowMigrate moves issues onto a workflow's current version, mapping removed statuses.
type WorkflowMigrate struct {
	WorkflowID uuid.UUID `json:"workflowId"`
	// Mapping of old status id -> new status id.
	Mapping map[string]string `json:"mapping"`
}

func (WorkflowMigrate) Kind() string { return "workflow_migrate" }

func (WorkflowMigrate) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 10} }

// PostFunction runs a side-effecting workflow post-function (notify, webhook).
type PostFunction struct {
	IssueID    uuid.UUID  `json:"issueId"`
	ActorID    *uuid.UUID `json:"actorId,omitempty"`
	Transition string     `json:"transition"`
	FromStatus string     `json:"fromStatus"`
	ToStatus   string     `json:"toStatus"`
	Notify     string     `json:"notify,omitempty"`
	Webhook    string     `json:"webhook,omitempty"`
}

func (PostFunction) Kind() string { return "post_function" }

func (p PostFunction) InsertOpts() river.InsertOpts {
	if p.Webhook != "" {
		return river.InsertOpts{Queue: QueueOutbound, MaxAttempts: 8}
	}
	return river.InsertOpts{}
}

// DeliverWebhook sends one outbound webhook delivery, retried with backoff.
type DeliverWebhook struct {
	DeliveryID uuid.UUID `json:"deliveryId"`
}

func (DeliverWebhook) Kind() string { return "webhook_deliver" }

func (DeliverWebhook) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueOutbound, MaxAttempts: 8}
}

// DeliverChat posts one Slack or Mattermost message, retried with backoff.
type DeliverChat struct {
	DeliveryID uuid.UUID `json:"deliveryId"`
}

func (DeliverChat) Kind() string { return "chat_deliver" }

func (DeliverChat) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueOutbound, MaxAttempts: 6}
}

// SlackMessage points at the Slack message a form was opened from ("Create issue" on a message).
type SlackMessage struct {
	Channel string `json:"channel"`
	TS      string `json:"ts"`
	Text    string `json:"text,omitempty"`
	Link    string `json:"link,omitempty"`
}

// SlackOpenForm opens the Create issue form for the person who ran /wfm create or chose the
// shortcut. Slack accepts the trigger for three seconds only, so the job is never retried.
type SlackOpenForm struct {
	TeamID      string        `json:"teamId"`
	SlackUserID string        `json:"slackUserId"`
	TriggerID   string        `json:"triggerId"`
	ResponseURL string        `json:"responseUrl,omitempty"`
	ProjectKey  string        `json:"projectKey,omitempty"`
	Message     *SlackMessage `json:"message,omitempty"`
}

func (SlackOpenForm) Kind() string { return "slack_open_form" }

func (SlackOpenForm) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueInteractive, MaxAttempts: 1, Priority: 1}
}

// SlackUnfurl previews the issue links someone posted in Slack.
type SlackUnfurl struct {
	TeamID    string   `json:"teamId"`
	Channel   string   `json:"channel,omitempty"`
	MessageTS string   `json:"messageTs,omitempty"`
	UnfurlID  string   `json:"unfurlId,omitempty"`
	Source    string   `json:"source,omitempty"`
	URLs      []string `json:"urls"`
}

func (SlackUnfurl) Kind() string { return "slack_unfurl" }

func (SlackUnfurl) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueInteractive, MaxAttempts: 3}
}

// SlackCreated tells the person who created an issue from Slack that it exists: in the thread
// of the message it came from when the bot can post there, otherwise in a direct message.
type SlackCreated struct {
	TeamID      string        `json:"teamId"`
	SlackUserID string        `json:"slackUserId"`
	IssueID     uuid.UUID     `json:"issueId"`
	Message     *SlackMessage `json:"message,omitempty"`
}

func (SlackCreated) Kind() string { return "slack_created" }

func (SlackCreated) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueInteractive, MaxAttempts: 4}
}

// SlackNotify sends one in-app notification to its recipient as a direct message in Slack, if
// they are in a connected workspace and want that kind there.
type SlackNotify struct {
	UserID  uuid.UUID `json:"userId"`
	IssueID uuid.UUID `json:"issueId"`
	// Link is set instead of IssueID for a notification that is not about an issue: the path
	// in the app it leads to.
	Link    string     `json:"link,omitempty"`
	ActorID *uuid.UUID `json:"actorId,omitempty"`
	What    string     `json:"kind"` // the notification's kind ("assigned", "mentioned", ...)
	Title   string     `json:"title"`
	Body    string     `json:"body,omitempty"`
}

func (SlackNotify) Kind() string { return "slack_notify" }

func (SlackNotify) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueOutbound, MaxAttempts: 5}
}

// DirectorySync reads the configured directory (Google Workspace or Keycloak) and reconciles users and groups.
type DirectorySync struct {
	Trigger string `json:"trigger"`
}

func (DirectorySync) Kind() string { return "directory_sync" }

func (DirectorySync) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateScheduled, rivertype.JobStateRunning}}}
}

// AutomationSchedule runs scheduled automation rules that are due.
type AutomationSchedule struct{}

func (AutomationSchedule) Kind() string { return "automation_schedule" }

// Maintenance purges expired sessions, anonymises deleted users past retention and prunes old webhook events.
type Maintenance struct{}

func (Maintenance) Kind() string { return "maintenance" }

// LicenceRenewals reminds the owners of software licences that renew soon (each reminder once).
type LicenceRenewals struct{}

func (LicenceRenewals) Kind() string { return "licence_renewals" }

// JiraImport runs a scan or an import of a Jira site (see the jiraimport package) in
// checkpointed steps; when a job has worked for its time budget it enqueues the next Seq.
type JiraImport struct {
	ImportID uuid.UUID `json:"importId"`
	RunID    uuid.UUID `json:"runId"`
	Mode     string    `json:"mode"`
	ActorID  uuid.UUID `json:"actorId"`
	Seq      int       `json:"seq"`
}

func (JiraImport) Kind() string { return "jira_import" }

func (JiraImport) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueOutbound, MaxAttempts: 5, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// ServiceDeskEvent follows up a change to a service request after it commits: emails to its
// customers and approvers (see the servicedesk package).
type ServiceDeskEvent struct {
	Event     string          `json:"event"`
	ProjectID uuid.UUID       `json:"projectId"`
	IssueID   uuid.UUID       `json:"issueId"`
	ActorID   *uuid.UUID      `json:"actorId,omitempty"`
	ActorType string          `json:"actorType"`
	Data      json.RawMessage `json:"data,omitempty"`
}

func (ServiceDeskEvent) Kind() string { return "service_desk_event" }

func (ServiceDeskEvent) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 8} }

// InboundEmail turns an email received by a service desk into a request or a reply.
type InboundEmail struct {
	ID int64 `json:"id"`
}

func (InboundEmail) Kind() string { return "inbound_email" }

func (InboundEmail) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 6, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// InboundEmailPoll reads new email from the IMAP mailbox (periodic, when one is configured).
type InboundEmailPoll struct{}

func (InboundEmailPoll) Kind() string { return "inbound_email_poll" }

func (InboundEmailPoll) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateScheduled, rivertype.JobStateRunning}}}
}

// SLACheck marks SLA clocks that went past their goal and raises sla.breached (periodic).
type SLACheck struct{}

func (SLACheck) Kind() string { return "sla_check" }

func (SLACheck) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateScheduled, rivertype.JobStateRunning}}}
}

// SLARecompute recomputes the SLA clocks of a service project's open requests after its SLA
// configuration changed.
type SLARecompute struct {
	ProjectID uuid.UUID `json:"projectId"`
}

func (SLARecompute) Kind() string { return "sla_recompute" }

func (SLARecompute) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 5, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateScheduled, rivertype.JobStateRunning}}}
}

// BulkOperation applies a bulk change to its issues one at a time (see the bulk package); when
// a job has worked for its time budget it enqueues the next Seq.
type BulkOperation struct {
	OperationID uuid.UUID `json:"operationId"`
	Seq         int       `json:"seq"`
}

func (BulkOperation) Kind() string { return "bulk_operation" }

func (BulkOperation) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 5, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// BulkRescue restarts bulk changes whose job stopped without finishing (periodic).
type BulkRescue struct{}

func (BulkRescue) Kind() string { return "bulk_rescue" }

func (BulkRescue) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateScheduled, rivertype.JobStateRunning}}}
}
