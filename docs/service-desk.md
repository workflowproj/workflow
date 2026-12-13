# Service desk

A service project is a help desk: the people you support (customers) raise requests in a
**help centre** at `/portal`, through forms you design, and follow them there; your team
(agents) works the requests in the normal app, from **queues**, against **SLAs**, with
**approvals** where a request needs one. Customers see the replies meant for them and never
the team's internal notes.

This is a first cut. What it covers, and what it does not yet, is listed under
[Scope](#scope) at the end.

## Setting up a help desk

1. **Projects → New project**, template **Service desk**, and under *Start with* the kind of
   team (see [Starters](#starters)). Service projects are private unless you choose otherwise:
   everyone who can browse the project works there as an agent and reads internal notes, so
   only add your team (Project settings → Members). An open service project shows a warning in
   its help centre settings.
2. The project comes ready to use: a *Service request* workflow, the starter's issue types and
   request types, six queues and SLAs on business hours (Monday to Friday, 09:00–17:00 UTC).
   Adjust them in **Project settings**: *Help centre*, *Request types*, *Queues* and *SLAs*.
3. **Customers** (a tab of the project): add the people you support by email. Someone without
   an account gets a customer account; people who already have an account are just added.
   - With **single sign-on** set up, the new person is emailed where to sign in and uses your
     identity provider; nothing asks them to choose a password. Their first sign-in is matched
     to the account by their verified email (see
     [Employees and single sign-on](#employees-and-single-sign-on)).
   - Otherwise, or when you pick *Email an invitation to choose a password* in the dialog, they
     get an invitation email (this needs local accounts, see
     [identity.md](identity.md#local-accounts)).

   Without an SMTP server either email is created but reaches nobody: the page says so (the
   API's `emailed` is `false`), and you can tell the person yourself, or an administrator can
   set up email or give them a temporary password. Agents with the `customer.manage` permission
   (project `member` and `admin` roles) add and remove customers.
4. Share the help centre's address, `WFM_PUBLIC_URL/portal/KEY`, shown in Project settings →
   Help centre.

### Starters

A service desk is not only for IT. The starter decides what a new desk begins with; all of it
can be changed afterwards, and the desk works the same whichever you pick.

| Starter | Issue types | Request types | Calls the people it supports |
|---|---|---|---|
| **IT help desk** (the default) | Service request, Incident, Change | Get IT help, Report a problem, Request new hardware, Request a change | customers |
| **HR service desk** | HR request, Case | Ask HR a question, Leave or absence, Change my details, Request a letter, New starter or leaver, Raise a concern | employees |
| **General service desk** | Request, Problem | Ask a question, Make a request, Report a problem | requesters |

The HR and general starters name the waiting status *Waiting for requester* instead of
*Waiting for customer*; the desk treats the two alike. Through the API the starter is
`deskStarter` (`it`, `hr` or `general`) on `POST /projects`, and `GET /project-templates`
lists them under the service template.

In an HR desk *Raise a concern* starts as a [confidential request type](#confidential-request-types)
with the person who created the desk as its only agent; name the others in Project settings →
Request types. Every other request is read by everyone who works in the project, so keep the
project private and its members to the HR team.

### Wording

Project settings → Help centre → *The people you support are called*: customers, employees,
colleagues, clients or requesters. The team's screens in that project follow it (the
*Employees* tab, *Reply to employee*, the settings' descriptions). It is wording only: the
people are still accounts with the organisation role `customer` where they have no other
access, and the API (`requesterTerm` on the service desk) and its paths keep their names.

### Who can raise requests

Project settings → Help centre → *Who can raise requests*:

- **Customers on the list** (the default): the people on the Customers page, plus the
  project's own members.
- **Customers and everyone in the organisation**: organisation members (not guests) can raise
  requests too without being listed.

**Self sign-up** (off by default) lets anyone with the sign-up link
(`/portal/signup/KEY`) create a customer account. They choose a password from a link emailed
to them, so the address is confirmed before the account can be used; an address that already
has an account gets an email saying so instead (the page answers the same either way, so it
does not reveal who has an account), and only customer accounts are added to the desk that way.
Without an email server (`WFM_SMTP_HOST` unset) that link would reach nobody, so the sign-up page
says sign-up is not available and asks people for an invitation; the help centre settings warn
about it next to the switch.
Addresses in the organisation's sign-in domains (`WFM_ALLOWED_DOMAINS` or a provider's own) can't
sign up: those people get their account from the identity provider. Sign-ups are throttled like
password resets.

## Customers

A customer is a person with the organisation role `customer`:

- They only use the help centre. The agent app sends them to `/portal`, and every API endpoint
  outside the portal, their own profile, sign-in and email settings answers `403 portal_only`
  — search, issues, comments, history, attachments, live updates, MCP and tokens included.
- They hold no project permissions: a group mapped to an organisation role does not raise a
  customer's role, and a customer cannot be added as a project member or lead a project. People
  pickers for assignees and new project members never offer them (`GET /api/v1/users` leaves
  customers out with `project`, or with `customers=false`).
- Only an administrator changing their own role (Administration → Users, which shows them as
  *Customer* and asks for confirmation) turns a customer into an agent, or an agent into a
  customer. Service accounts are never customers.
- They see a request when they raised it, when an agent shared it with them (*Shared with*,
  in the issue's Service request panel), or when they are asked to approve it.
- They sign in with a password (local accounts) or, if your identity provider lets them in,
  with SSO: an account created as a customer stays a customer when its owner signs in with SSO
  (matched by verified email). Organisation members can also be customers of a desk; they keep
  their normal access.

### Employees and single sign-on

For a desk whose requesters are your own staff (HR, facilities, internal IT), accounts are
matched to your identity provider by **verified email**, so nobody needs a second password.
There are two ways to let people in, and they can be mixed:

- **No list at all.** Set *Who can raise requests* to *Customers and everyone in the
  organisation*. Anyone who is an organisation member can then raise requests, including people
  whose account is created at their first sign-in (`WFM_JIT_PROVISIONING`, see
  [identity.md](identity.md#who-gets-an-account)) or by directory sync. Those people are full
  members: they can also open the app and see projects that are not private.
- **Help centre only.** Add people on the Customers tab by email. Each gets a `customer`
  account and an email saying where to sign in; when they sign in with single sign-on, the
  provider's verified email links them to that account and they stay a customer.

The email has to match exactly what the provider asserts (case does not matter), the provider
must mark it verified, and its domain must be allowed (`WFM_ALLOWED_DOMAINS`). An unverified
address never claims an account. In the API, `signIn` on `POST /projects/{key}/customers` is
`sso` or `invitation`; left out, it is `sso` when a provider is configured. The answer's
`notified` says a new account was told where to sign in, as `invited` says an invitation was
sent.

## Request types and forms

A request type is something people can ask for (*Get IT help*, *Request new hardware*, *Leave
or absence*). Each has a name, description, icon (IT, people, calendar, money and other
general ones), a group heading in the help centre, an order, the issue type it creates, an
ordered form, and optionally an approval.

The **form** maps each question to an issue field: summary, description, priority, due date, or
a custom field of type text, URL, number, date, checkbox, select or multiselect that applies to
the project and issue type (user and version fields are not offered: they would show customers
the project's people and releases). Each question has a label, help text and *required*.
Without a summary question, the request type's name becomes the summary.

A question can be **conditional**: *Show when* an earlier select, multiselect, checkbox or
priority question has one of the chosen answers (any of them for a multiselect; *Ticked* or
*Not ticked* for a checkbox). The help centre shows and hides it as the customer answers, and
conditions chain: a question that depends on a hidden question is hidden too. *Required* only
applies while a question is shown, and the server ignores answers to hidden questions, so a
request can't carry a value its form never asked for. For example, on *Request access*:

| Question | Shown when |
|---|---|
| Category (Access, Hardware, Other) | always |
| System (prod, staging) | Category is Access |
| Justification | System is prod |

Conditions are checked when the request type is saved: the question tested must come earlier
in the form and the answers must be among its choices. If a tested question is later removed
from the form, the question that depended on it is shown again; deleting one of its options
drops that answer from the condition.

### Tailoring by request type

- **Workflow**: a request type creates issues of its issue type, and each issue type has its own
  workflow. For a different process (*Access request*: Requested → Approved → Provisioned),
  create the workflow (Project settings → Workflows), an issue type that uses it (Project
  settings → Issue types), and pick that issue type on the request type.
- **SLAs**: an SLA goal can match request types (see [SLAs](#slas)), so *Incident* can have a
  1-hour first response and *New laptop* a 2-day resolution.
- **Queues**: queues are searches, so a queue per request type is
  `"Request type" = "Request access" AND statusCategory != Done`.

An issue with a request type is a **service request**: its reporter and the people it is shared
with see it in the help centre. Agents can create issues in a service project as usual; they
are not shown to anyone in the help centre until given a request type (Service request panel →
*Request type*).

### Confidential request types

Some requests should not be read by everyone on the desk: a grievance, a disciplinary case, a
whistleblowing report. Turn on **Only named agents see these requests** on the request type
(Project settings → Request types → edit) and name its **agents**, people who work in the
project. From then on:

- Only those agents open, search for or work the type's requests. To everyone else in the
  project, project and organisation admins included, the requests do not exist: the issue
  answers "not found", and search, boards, queues, filters, dashboards, reports, exports, the
  timesheet, notifications, mentions, live updates and the MCP server leave them out.
- The person who raised a request, the people it is shared with and its approvers follow it in
  the help centre and by email as usual.
- Webhooks, automation rules, chat channels, Slack previews and `/wfm` commands, and commit
  or pull request links never see or change a confidential request. SLAs, approvals and the
  emails to the requester work as for any request.
- A confidential request stands alone: it has no parent, sub-tasks, links, sprint or release
  and cannot move to another project, because each of those would show it beside other work.
  The API answers `409 confidential_request`. For the same reason a type can't be made
  confidential while one of its requests has any of those, and an issue that has them can't
  be given a confidential type.
- It is assigned to and watched by the type's agents only. Someone taken off the agents
  loses the requests assigned to them and the notifications they held about them.

Who the agents are is changed by one of them or by an organisation admin, never by a project
admin who is not an agent; so is turning confidentiality off, which shows the type's requests
to the whole desk again. Each change is on the audit log (`request_type.confidential`) with
the agents' ids. Only an agent of the type gives it to an existing issue (Service request
panel → *Request type*).

What it does not hide: that the type exists and how many requests it has (the request type
list shows a count, and issue numbers skip), and the audit log's record that a request was
deleted (its key, not its summary). People who administer the server or its database read
everything, as with any data in Workflow. An organisation admin can make themselves an agent;
the audit log shows it.

## The conversation: replies and internal notes

In a service project every comment is either

- a **reply to the customer** — shown in the help centre and emailed to the customer, or
- an **internal note** — seen only by agents.

The comment box offers **Add internal note** and **Reply to customer**; internal notes are
tinted and labelled in the issue. Comments are internal unless an agent chooses to reply:
comments from automation rules, smart commits and transition screens are internal (a transition
screen has a *Send this comment to the customer* box). Through the API, `visibility: public`
on `POST /issues/{key}/comments` (or `commentVisibility` on a transition) makes a reply; MCP's
`add_comment` takes `visibility` too, and `get_issue` labels each comment. Comments customers
write in the help centre are replies, and a reply from the customer moves a request that was
*Waiting for customer* back to *Waiting for support*.

The history records which kind each comment was (*added an internal note*, *replied to the
customer*); webhook and automation payloads for `comment.created` carry
`data.visibility`. Software projects' comments are unchanged.

Files customers attach in the help centre are visible to agents and the customer; files agents
attach are internal (labelled *agents only*).

## Queues

Queues are named, ordered searches within the project, with live counts, on the project's
**Queues** tab — the default view of a service project. The defaults are *Unassigned*,
*Assigned to me*, *Waiting for customer*, *SLA at risk*, *SLA breached* and *All open*;
project admins edit them in Project settings → Queues. Every queue row shows the request's
SLA clocks; opening a row opens the request beside the queue.

## SLAs

Two clocks run on every service request that a goal applies to:

- **Time to first response** — from creation until an agent first replies to the customer (an
  internal note does not count), or the request is resolved without a reply. It runs once.
- **Time to resolution** — from creation until the request enters a done status. Reopening it
  starts a new cycle with a fresh goal.

**Goals** (Project settings → SLAs) are tried in order; the first whose conditions all match
the request applies: priorities, request types and a query (each optional), a target (in
working minutes or hours) and a **calendar**. A request no goal matches has no clock for that
SLA. **Pause statuses** stop a clock while the request is in them (by default *Waiting for
customer* and *Pending approval*).

**Calendars** say what working time is: a time zone, working hours per weekday (several spans
a day are allowed; `24:00` ends a day at midnight) and days off. A goal without a calendar
counts around the clock. Working time follows the time zone's clock, so daylight-saving
changes move the working hours with local time.

A clock is **breached** once its working time passes the target. A job checks every minute and
raises the `sla.breached` event once per clock: automation rules can trigger on it, it is
delivered to webhooks subscribed to it, and the assignee gets an *SLA breaches* notification.

Clocks are stored per request and recomputed from the request's history whenever it changes
(status, priority, request type, comments) in the same transaction; saving the SLA settings
recomputes every open request in the background. The issue view's Service request panel shows
each clock (time left, paused, met or missed) with its goal and calendar; queues show them too.
Times are working time, so they are written in hours (`40h` is a business week), never days.

In searches (see [search.md](search.md#service-desk)):

```
"Time to first response" = breached()
"Time to resolution" < remaining("2h") AND "Time to resolution" > remaining("0m")
"Time to resolution" = paused() ORDER BY "Time to resolution"
```

## Approvals

A request type can ask for approval before the team starts work: named people and/or the
members of a group (as of when the request is raised), approved when **any one** or **all** of
them approve; one decline declines. Whoever raised the request is never one of its approvers, so
nobody approves their own request (a request whose only approver is its reporter goes ahead
without one). The request waits in **Pending approval** (its SLA clocks
paused), approvers are emailed, and they decide — with an optional comment — from the help
centre (**Approvals**, also for approvers who are not customers) or the issue's Service request
panel. The decision moves the request to the request type's *approved* status (default
*Waiting for support*) or *declined* status (default *Declined*, resolution *Won't Do*), and each
decision is recorded in the history. People cannot run the workflow's approval transitions
(*Request approval*, *Approve*, *Decline*): their condition reserves them for the service desk
(and automation rules), so nobody skips an approval by changing the status. A request that has
left *Pending approval* (an agent or a rule moved it on) no longer waits for its approval: it
drops off the approvers' lists, and a late decision is refused rather than moving it again.

## The help centre

`/portal` has its own layout for customers and anyone raising requests:

- **Get help**: the desks you can raise requests in, then a desk's request types by group,
  then the request type's form.
- **My requests**: what you raised or what was shared with you, open or closed, most recently
  updated first. A request's *last update* is the latest thing its customer can see: a reply
  from either side, a status change or a file added in the help centre. Internal notes and
  other changes agents make (the assignee, labels) don't move it.
- A **request**: status, details from the form, the conversation (replies only) with a reply
  box, files (attach yours), approvals, and who it is shared with.
- **Approvals**: requests waiting for your decision.
- **Profile**: your account, password and two-factor authentication, and request emails.
- **What's new**: a desk's page of release notes, linked from the desk (below).

It works on phones, follows the light/dark theme, and its pages are part of the accessibility
checks in the end-to-end tests.

### Look

Each desk's part of the help centre uses its project's logo and colour (Project settings →
General → Appearance), and its page opens with a banner in that colour: Project settings → Help
centre → *Banner heading* is the welcome written across it, or the desk's name when left empty.
The desk's emails to the people it supports carry the same logo and colour. A desk without its
own uses the organisation's. See [branding.md](branding.md).

### What's new

A help centre can tell its customers what changed in the products behind it. In Project settings
→ Help centre → *What's new*, a project admin of the desk chooses the software projects whose
release notes it shows; they can only choose projects they can browse, and not service projects.
In those projects, people with `release.manage` publish a release's notes from the release page
(*Show on the help centres' What's new*, see [releases.md](releases.md#release-notes)).

Everyone who may raise requests in the desk then finds **What's new** on the desk's page
(`/portal/KEY/whats-new`): the published notes of the chosen projects, newest first, each with
the product's and the release's names, its date (when it was released, else its planned date)
and the notes rendered as Markdown (raw HTML is not rendered, and issue keys are not links).
Nothing else about the releases reaches the help centre: no issues, no statuses, no people.
Unpublishing the notes, or removing the project from the desk, takes them off at once. Someone who
may not raise requests in the desk gets `404`, like every other portal page; the integration tests
check that customers cannot read unpublished notes, notes of projects the desk did not choose, or
another desk's notes.

## Closing a help desk

Archiving the service project closes its help centre ([projects.md](projects.md)):

- The help centre leaves the list customers choose from, and refuses new requests and sign-ups.
- Customers can still read their requests, which say "This help centre is closed". Replies, files
  and approval decisions are refused (`409 desk_closed`).
- Agents can still read requests and queues, but can't change anything.
- Nobody is notified of SLA breaches, while it's closed or after it's restored.

Restoring the project opens the help centre again.

## Emails

Customers get emails about their requests (notification kind **My requests**): the request was
received (with its key), an agent replied, the request is waiting for them, and it was
resolved. Approvers get **Approvals** emails when their decision is needed. Both are sent
immediately (no digest), link to the help centre and carry the usual unsubscribe link and
*Manage email notifications* (the help centre profile). People who work in the project get
the normal agent notifications instead; internal notes are never in a customer's email. See
[notifications.md](notifications.md).

## Email to the desk

A desk can have an email address. Emails to it become requests, and customers can answer the
desk's emails: their answers are added to the request as replies, as if they had replied in
the help centre.

### Setting it up

1. The server's administrator sets up incoming email
   ([deployment.md](deployment.md#incoming-email)): either a mail service posts each email to
   the server's email webhook (`WFM_INBOUND_EMAIL_TOKEN`; recipes for a Cloudflare Email Worker,
   Postfix, SendGrid, Mailgun and Postmark), or the workers read a mailbox over IMAP
   (`WFM_INBOUND_IMAP_*`, e.g. Gmail with an app password). Administration → Email shows
   whether it is on.
2. A project admin opens Project settings → Help centre → **Email** and sets:
   - **Email address**: the address customers write to, e.g. `help@example.com`. Mail for it
     must reach the webhook or the mailbox. One webhook or mailbox serves every desk; each email
     goes to the desk whose address it was sent to (the delivering service's recipient, then
     `Delivered-To`, `X-Original-To`, `To` and `Cc`). The address can't be Workflow's own
     sending address (`WFM_SMTP_FROM`), a person's address in Workflow or another desk's.
   - **New requests by email**: the request type of emails that start a new conversation. Its
     form can only require a summary and a description. Without one, the desk takes only
     replies by email.
   - **Who can raise requests by email**: the desk's customers (the default), or anyone. With
     *anyone*, an unknown sender gets a customer account and joins the desk's customers (no
     invitation is sent: the *request received* email links to the help centre, where they can
     set a password through *Forgot password*). Addresses at a sign-in domain (single sign-on)
     are still turned away, and at most 10 accounts are made per desk per hour.

The section's **Recent emails** lists the last 50 emails to the desk and what became of each:
added (with the request), ignored or turned away, with the reason.

### What happens to an email

- **A reply** to one of the desk's emails is added to its request as a reply from the sender,
  shown in the help centre, *via email*. Only the new text is kept: the quoted email below it,
  "On … wrote:" lines, Outlook's "From:/Sent:" header block and signatures are cut, as is
  everything under the `##- Reply above this line -##` marker the desk's emails start with.
  Attachments are added to the request, and customers see them. A reply to a request waiting
  for the customer hands it back to support, as in the help centre; it does not count as the
  team's first response for SLAs.
- **A new email** raises a request of the chosen type: the subject (without `Re:`/`Fwd:`) is
  the summary and the text is the description. The request's channel is *email* (the request
  panel says *Raised by email*), and the sender gets the usual *request received* email.
- Plain text stays plain: characters Markdown would act on (`*`, `#`, `[`, `<`…) are escaped,
  so an email can't add links, mentions or formatting it didn't have. HTML-only emails are
  turned into text first.

A reply is matched to its request by, in order:

1. the email it answers (`In-Reply-To` or `References`): each email the desk sends a customer
   has a Message-ID signed with `WFM_SECRET_KEY`, naming the request and the person, so it
   can't be guessed or altered;
2. the thread reference every email about an issue carries (`issue.<id>@<host>`);
3. `[KEY-123]` in the subject, only when `WFM_INBOUND_EMAIL_AUTHSERV_ID` names your mail
   server and its `Authentication-Results` header says the sender passed DMARC (a subject is
   easy to forge; a DMARC pass ties the sender's address to their domain).

An email that matches nothing is a new request. A match counts only within the desk the email
was sent to, and only from someone the request belongs to: its reporter or a person it is
shared with. Others are turned away, as are approvers (they decide in the help centre) and the
project's agents (they reply in Workflow).

### What is never answered

The desk never answers a machine, so it can't get into a loop with an auto-responder:

- emails marked as automatic (`Auto-Submitted` other than `no`, `Precedence: bulk` or `junk`,
  `X-Autoreply`, `X-Autorespond`), delivery reports and bounces (`multipart/report`, an empty
  `Return-Path`, mailer-daemon and postmaster senders) are ignored;
- so is email from the desk's own address, any desk's address or Workflow's sending address,
  and anything carrying the `X-Workflow-Loop` header the desk's emails carry;
- one sender can add at most 20 requests or replies to a desk an hour; more are turned away.

Mailing lists are not ignored (`Precedence: list`), so a list or group address forwarding to
the desk works. Emails are stored once (by Message-ID), so a mail service that delivers twice
adds nothing twice. Their content is kept for 30 days and the record of them for 90.

## Security model

- The `customer` organisation role grants nothing in the authorisation model (`internal/authz`);
  the portal acts for the customer through a portal actor scoped to one desk, created only
  after the service desk has checked the request's visibility (reporter, participant or
  approver) or the right to raise requests.
- An HTTP allowlist keeps customers to `/api/v1/portal/…`, sign-in and their own profile,
  password, two-factor and email settings; everything else answers `403 portal_only`.
- Portal endpoints answer `404` for anything a customer may not see, whether or not it exists.
- Portal responses are built from separate, minimal types: public comments and attachments
  only, people's names and avatars without email addresses, no internal fields.
- Email to the desk acts as the sender through the same portal actor, after the same checks
  as the help centre (raising requests on the desk; being the request's reporter or a
  participant). The webhook needs its token; a reply is matched only by a signed Message-ID,
  the issue's thread reference within the desk it was sent to, or a subject with a trusted
  DMARC pass. A sender's address is otherwise taken at its word, as email always is: anyone
  who can send mail as a customer can add to that customer's requests, which is why agents and
  approvers can't act by email.
- [Confidential request types](#confidential-request-types) are enforced where issues are
  read (`internal/tracker/confidential.go`): the single-issue loader, the base of every search,
  the one function that makes notifications, and the event bus (live updates per subscriber;
  webhooks, rules and chat not at all). Database triggers refuse what would tie a confidential
  request to another issue, whichever code path writes.
  `internal/integration/servicedesk_confidential_test.go` checks each of these.
- The integration tests in `internal/integration/servicedesk_test.go` check that customers can
  never list or read other customers' requests or see internal notes — through the portal and
  agent APIs, search, live updates, emails, attachments, history, MCP and webhook payloads —
  and cannot use search or any agent endpoint.

## API

Agents: `GET`/`PATCH /projects/{key}/service-desk` (`releaseNotesProjectKeys` chooses What's
new's projects; `emailAddress`, `emailRequestTypeId` and `emailSenders` set up email),
`GET /projects/{key}/service-desk/emails` (the last 50 emails, project admins), `…/request-types`,
`…/customers`, `…/queues` (and `/queues/{id}/issues`), `GET`/`PUT /projects/{key}/slas`,
`GET`/`PATCH /issues/{key}/request` (request type, SLAs, approvals, participants; `confidential`
says whether only the type's agents see it), a request type's `confidential` and `agentIds`,
`POST /issues/{key}/participants`, `POST /issues/{key}/approvals/{id}`.

Help centre: `GET /portal/projects`, `GET /portal/projects/{key}`,
`GET /portal/projects/{key}/whats-new`, `POST /portal/projects/{key}/requests`, `GET /portal/requests`, `GET /portal/requests/{key}`,
`POST …/comments`, `POST …/attachments`, `POST …/approval`, `GET /portal/approvals`,
`GET /portal/attachments/{id}`, and `GET`/`POST /portal/signup/{key}` (signed out).
[`api/openapi.yaml`](../api/openapi.yaml) has the details.

## Scope

Included: service projects, request types with forms, customers (invited, SSO or
self-signed-up), the help centre, replies and internal notes, queues, SLAs with calendars and
breach events, approvals, customer and approver emails, email to the desk, and What's new.

Not included yet:

- People copied on an email (`Cc`) are not added to the request; share it with them from the
  request panel. Approvals can't be decided by email.
- A knowledge base, canned responses, customer satisfaction surveys, organisations of
  customers, and SLA reports.
- Changing a comment's visibility after posting it (delete and re-post instead); sharing an
  agent's attachment with the customer (paste a link in a reply, or ask them to attach it).
- Automation comments are always internal; there is no rule action that replies to the customer.
- The service desk relies on the workflow's status names *Pending approval* and *Waiting for
  customer* or *Waiting for requester* (approvals and the customer-reply rule); renaming those
  statuses turns those features off for the desk.
- Confidentiality is per request type, not per request, and its agents are named people (not
  groups or roles).
- Recomputing an SLA applies the current goal and calendar to the whole history of a request;
  clocks do not remember the goal that applied at the time.
- `sla.breached` is raised by a check that runs every minute. A clock that goes over its goal and
  is then stopped (the request resolved, or the first reply sent) before the check sees it, for
  example while the workers are down, raises no event; the breach still shows on the request. A
  clock that was paused meanwhile raises it when it runs again.
