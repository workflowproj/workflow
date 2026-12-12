# Notifications and email

People are notified in the app (the bell, and *Notifications*) and, depending on their
settings, by email: right away, in a daily digest, or not at all.

## What people are notified about

| Kind | Who | Email by default |
|---|---|---|
| **Assigned to me** | the new assignee, when an issue is created for them or assigned to them | immediately |
| **Mentions** | people [mentioned](#mentions) in a comment, an issue's description or a transition's comment | immediately |
| **Comments** | the reporter, the assignee and everyone watching the issue | daily digest |
| **Status changes** | the reporter, the assignee and everyone watching the issue, plus whoever a workflow transition's `notify` post-function names | daily digest |
| **Automation** | whoever an automation rule's *Notify* action names | daily digest |
| **SLA breaches** | the assignee of a service request that misses an SLA goal | immediately |
| **Licences** | the owner of a [software licence](licences.md): [renewal reminders](licences.md#renewal-reminders) and comments on the licence | immediately |
| **My requests** | customers following a service request in the help centre: received, replied to, waiting for them, resolved | immediately (no digest) |
| **Approvals** | people asked to approve a service request | immediately (no digest) |

*My requests* and *Approvals* are the [service desk](service-desk.md#emails)'s emails; they link
to the help centre and are the only kinds customers have. Customers get no in-app notifications,
and people who work in the project get the normal kinds above instead of *My requests*.

*Licences* notifications are not about an issue: they open the licence, are emailed one by one
when set to *immediately*, and are listed under **Licences** at the end of the daily digest when
set to that.

Nobody is notified about their own changes. Creating an issue, commenting on it or being
assigned to it makes you a watcher; anyone can watch or stop watching an issue from its page.

A [bulk change](search.md#change-many-issues-at-once) notifies people for each issue it changes,
as changing them one by one would. Project or organisation admins can turn **Send
notifications** off for one: then nobody gets in-app notifications, emails or chat messages
about it, including anyone its comment [mentions](#mentions). Webhooks, automation rules and help centre customers' emails are unaffected, and
webhook payloads carry `"quiet": true` in `data`.

### Mentions

Type `@` in a comment, an issue's description (when creating or editing it) or a transition's
comment, then a few letters of a name or email: Workflow lists the people who can see the
project. Pick one with the arrow keys and Enter (or Tab), or click; Escape closes the list. The
mention shows as the person's name, and they're notified once:

- a comment that mentions someone who'd hear about it anyway (as its reporter, assignee or a
  watcher) notifies them of the mention only, not also of the comment;
- editing a comment or a description notifies only the people the edit adds;
- mentions inside `code` or a code block are examples, and notify nobody.

A mention never gives access. Only active people who can browse the project are notified: never
customers, service accounts or you. So in a service project, an internal note's mentions reach
agents only, and text from the help centre (a customer's request or reply) notifies nobody.
Customers see a mention in a reply as plain text, "@Ada Lovelace".

Mentioning someone doesn't make them a watcher.

## Email notifications

Everyone chooses in **Profile → Email notifications**:

- per kind: **Immediately**, **Daily digest** or **Off**;
- when the digest arrives: an hour of the day and a time zone (UTC until changed; the page
  offers the browser's zone);
- **Pause all**, which stops every notification email until it is turned off again. Nothing
  piles up while paused: notifications from that time stay in the app only.

The same settings are available to API and MCP clients at
`GET`/`PATCH /api/v1/me/email-notifications`.

Emails only go to active people, never to service accounts, and only about issues in projects
the person can still browse: if someone loses access, or is deactivated, between a change and
the email, the email is not sent.

### Slack direct messages

With [the Slack app](chat.md#the-slack-app) connected, **Profile → Slack notifications** lets
everyone choose, per kind, whether a notification is also sent to them as a direct message in
Slack. *Assigned to me*, *Mentions*, *SLA breaches* and *Licences* are on until changed; the others are
off. Messages go out right away, one per notification, and link to the issue or the licence.

People are found in Slack by their email address; someone who is not in the connected workspace
simply gets no messages. The same rules as for email apply: nobody is messaged about their own
changes or about projects they can no longer browse, and deactivated people, service accounts
and service desk customers get nothing. Bulk changes made with notifications turned off send no
messages either. API and MCP clients use `GET`/`PATCH /api/v1/me/slack-notifications`.

### Immediate emails

An immediate email waits a short window (`WFM_EMAIL_BATCH_WINDOW`, 2 minutes) and then sends
everything that happened to the issue for that person meanwhile, so an assignment, a comment
and a status change in quick succession arrive as one email ("3 updates on PLAT-12"). The
subject is the issue key and summary, and the emails about one issue carry the same
`References` header so mail clients thread them.

### The daily digest

Once a day at the chosen hour, people with anything waiting get one email summarising it,
grouped by issue (most recently active first, up to 25 issues and 8 updates per issue, with a
link to the rest). The worker checks for due digests every 5 minutes, so a digest can arrive a
few minutes after the hour; a digest is only sent when something happened.

### What an email contains

What happened and who did it, the issue key, summary, current status and project, a comment
excerpt (about 600 characters; inline Markdown — code, bold and links — is rendered, everything
else is shown as written), a button to the issue at `WFM_PUBLIC_URL/browse/KEY`, and a footer
saying why the email was sent, with **Manage email notifications** and an unsubscribe link.
Every email has a plain-text part and a simple HTML part with inline styles and no remote
images; clients that support it get a dark version.

Emails to customers about their requests are different when the desk takes email
([service-desk.md](service-desk.md#email-to-the-desk)): they have the desk's address as
`Reply-To`, start with a `##- Reply above this line -##` marker, and carry a signed
`Message-ID` and an `X-Workflow-Loop` header, so a customer's answer is added to the request
and an auto-reply is never answered.

### Unsubscribing

Every notification email has a one-click unsubscribe link, also offered to mail clients
through the `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click` headers
([RFC 8058](https://www.rfc-editor.org/rfc/rfc8058)). The link of an immediate email turns off
the kinds of notification it contained; the digest's link turns off the digest (every kind set
to *Daily digest*). The page behind the link asks before changing anything (so link scanners
cannot unsubscribe anyone) and also offers to pause all notification emails; mail providers'
one-click requests (`POST`) apply at once.

The link is `WFM_HOOKS_PUBLIC_URL/hooks/email/unsubscribe?t=…`. It is served by the `hooks`
mode, the internet-facing one, because mail providers send one-click requests from the
internet; with a single public URL that is simply `WFM_PUBLIC_URL`. The token is signed with
`WFM_SECRET_KEY`, so it cannot be guessed or changed to unsubscribe someone else, and it does
not expire. Providers such as Gmail honour one-click unsubscribe only for DKIM-signed mail:
sign outgoing mail for the `WFM_SMTP_FROM` domain at your mail server or provider.

## Setting up email

Set `WFM_SMTP_HOST` and the other `WFM_SMTP_*` variables (see
[Configuration](configuration.md#email)) and restart. **Administration → Email** shows how mail
is sent, the sender address, where links point, and has **Send test email**, which sends to you
right away (not through the queue) so that a wrong host, port, TLS mode or password shows up
immediately as an error.

Without an SMTP server nothing is delivered: emails are logged and kept in memory. In
development (`WFM_ENV=development`) the kept emails are listed at
`GET /api/v1/dev/mailbox?to=address`.

## How it works

1. A change commits and its domain event is processed by the worker, which creates the in-app
   notifications. At that moment each recipient's settings decide how the notification is
   emailed (immediately, in the digest, or not), and that is stored with it.
2. For an immediate email, a job is scheduled one window ahead, unique per person, issue and
   window, so further changes join it. When it runs it sends everything still waiting for that
   person on that issue, then marks it emailed.
3. A periodic job (every 5 minutes) queues a digest job for each person whose digest time has
   passed since their oldest waiting notification; the digest job sends and records the time.
   The same periodic job requeues any immediate email that should long have gone (a safety net).
4. Emails are queued as `email_send` jobs in the same transaction that marks the notifications
   emailed, and sent with retries.

Before sending, each job checks again that the person is active, not paused, can still browse
the project and still wants that kind of email.
