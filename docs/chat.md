# Slack and Mattermost

Three integrations, each optional:

- **Channel notifications** — a project posts what happens (new issues, status changes,
  comments, sprints, releases, pull requests, failed pipelines) into Slack or Mattermost
  channels, through each channel's incoming webhook. Automation rules can post too.
- **The `/wfm` command** — look up an issue or run a search from chat.
- **[The Slack app](#the-slack-app)** — connect a Slack workspace once, then pick channels by
  name instead of pasting webhook URLs, create issues from Slack, preview issue links, and send
  people their notifications as direct messages.

## Channel notifications

1. Create an incoming webhook for the channel:
   - **Slack**: create (or reuse) a Slack app → *Incoming Webhooks* → *Add New Webhook to
     Workspace*, pick the channel. The URL looks like `https://hooks.slack.com/services/…`.
   - **Mattermost**: *Integrations* → *Incoming Webhooks* → *Add*, pick the channel. The URL looks
     like `https://mattermost.example.com/hooks/…`.
2. In Workflow: Project settings → **Chat** → *Add channel*. Choose Slack or Mattermost, paste the
   URL, give it a name people recognise (`#team-payments`), and pick the events:

| Event | Posted when |
|---|---|
| `issue.created` | an issue is created |
| `issue.transitioned` | an issue changes status |
| `issue.assigned` | an issue's assignee changes |
| `comment.created` | someone comments (the first 400 characters are quoted) |
| `sprint.started`, `sprint.completed` | a sprint starts or completes (with its goal and how many issues carried over) |
| `release.released` | a release ships |
| `pr.opened`, `pr.merged` | a linked pull/merge request opens or merges |
| `pipeline.failed` | a linked CI pipeline fails |

   *Everything* also covers event types added in later versions. An optional **query filter**
   limits issue events to matching issues, e.g. `type = Bug AND priority >= High` for an
   on-call channel; it does not apply to sprint and release events, nor to messages from
   automation rules, and `currentUser()` matches nobody here.
3. *Send test* posts a test message; the channel's delivery log shows each message's status.

Messages use Slack Block Kit and Mattermost attachments, link to the issue, and are coloured by
status category. The webhook URL is a credential: it is stored encrypted and never shown again
(the list shows only its host and last characters; leave the field empty when editing to keep
it). Deliveries are queued after the change commits; network errors, 5xx and 429 answers are
retried with backoff, while other answers (a deleted channel, a revoked webhook) are recorded as
failed. Pause a channel to stop messages without losing its settings.

**Automation**: the `chat` action posts a message of your own to one of the project's channels,
with the usual templates — e.g. *when an issue enters a done status, post
"🎉 {{issue.key}} {{issue.summary}} is done" to #releases* (a template in the gallery). Removing a
channel pauses the rules that post to it. See [automation.md](automation.md).

### Self-hosted Mattermost on a private network

Outbound calls refuse private addresses (SSRF protection). Allow your Mattermost host by name —
only that host may resolve to a private address:

```sh
WFM_OUTBOUND_ALLOWED_HOSTS=mattermost.corp.example        # or .corp.example for a whole domain
```

In Kubernetes, worker egress allows port 443 by default; if Mattermost listens on another port
(8065), add a `networkPolicy.egress.extraRules` entry for it.

## The `/wfm` command

```
/wfm PLAT-12                                   show an issue (status, assignee, type, priority)
/wfm search assignee = "ada@example.com" AND statusCategory != Done
/wfm create [PROJECT]                          open the Create issue form (needs the Slack app)
/wfm help
```

Answers are only visible to the person who asked. Looking up and searching are **read-only** and only see
**open projects**, because a chat workspace can include guests without accounts here; set
`WFM_CHAT_COMMAND_PROJECTS=PLAT,OPS` to choose the projects explicitly (private projects only
appear when listed).

**Slack**: in your Slack app → *Slash Commands* → *Create New Command*: command `/wfm`, request
URL `<WFM_HOOKS_PUBLIC_URL>/hooks/chat/slack`. Copy *Signing Secret* from *Basic Information* into
`WFM_SLACK_SIGNING_SECRET`. Requests are verified with Slack's signature and rejected when older
than five minutes.

**Mattermost**: *Integrations* → *Slash Commands* → *Add*: trigger word `wfm`, request URL
`<WFM_HOOKS_PUBLIC_URL>/hooks/chat/mattermost`, method POST. Put the generated token in
`WFM_MATTERMOST_COMMAND_TOKENS` (comma-separated if you have several teams).

Without the secret or token, the endpoint answers 404.

## The Slack app

One Slack app for the whole organisation. Once it is added to a workspace:

| | |
|---|---|
| **Channels** | Project settings → Chat → *Add channel* offers the workspace's channels by name; the app's bot posts the same messages a webhook would. Webhook channels keep working and can be used side by side. |
| **Create issues** | `/wfm create` (or `/wfm create PLAT`) opens a form: project, type, summary, description, priority. The *Create issue* shortcut on a message does the same with the message's text and a link to it as the description. |
| **Link previews** | A link to an issue pasted in Slack shows its summary, status, assignee, type and priority. |
| **Direct messages** | People get the notifications they choose as direct messages from the app. See [notifications.md](notifications.md#slack-direct-messages). |

### Setting it up

An organisation admin does this once, under **Administration → Slack**:

1. At <https://api.slack.com/apps> choose *Create New App* → *From a manifest*, pick the workspace
   and paste the manifest shown on the page. It already contains this server's addresses, the
   `/wfm` command, the two shortcuts, the events and the bot's permissions.
2. From the app's *Basic Information* page, set on the server (in the Secret) and restart:

   ```sh
   WFM_SLACK_CLIENT_ID=…
   WFM_SLACK_CLIENT_SECRET=…
   WFM_SLACK_SIGNING_SECRET=…     # the same one the /wfm command uses
   ```
3. Back on Administration → Slack, choose **Add to Slack** and approve the app. The workspace
   appears as connected.

Slack calls `<WFM_HOOKS_PUBLIC_URL>/hooks/chat/slack` (the command), `…/hooks/chat/slack/events`
and `…/hooks/chat/slack/interactive`; all three must be reachable from the internet and every
request is verified with Slack's signature. *Add to Slack* returns to
`<WFM_PUBLIC_URL>/integrations/slack/callback`, which only your administrators' browsers need to
reach. Changing `WFM_PUBLIC_URL` or `WFM_HOOKS_PUBLIC_URL` means updating the app in Slack: copy
the manifest again.

The bot's permissions: `chat:write`, `chat:write.public` (post to public channels without being
invited), `channels:read`, `groups:read` (list channels), `commands`, `links:read`, `links:write`
(previews), `users:read`, `users:read.email` (match people by email) and `im:write` (direct
messages). It reads no messages: it only receives the links to this server that people post.

### Who is who

A Slack member is matched to the **active Workflow account with the same email address**. What
they do from Slack is done as that account, with its permissions, and the issue history reads
"Ada via Slack". A member whose address matches nobody is told so and nothing is created;
customers of a service desk and service accounts are never matched. Slack is asked again after
an hour when someone acts from Slack, so a changed email address takes effect by then;
deactivating an account stops everything at once, because the account itself is checked every
time.

### Channels

Public channels are listed, and private ones the app was invited to (`/invite @Workflow` in the
channel). If Slack refuses a message, the channel's delivery log says why: for example the app
is not in a private channel, or the channel was archived.

### Link previews

Everyone in a channel sees a preview, including guests without accounts here, so previews follow
the `/wfm` rule: only **open projects**, or the ones listed in `WFM_CHAT_COMMAND_PROJECTS`. Other
links are left as plain links.

### Disconnecting

*Disconnect* on Administration → Slack forgets the workspace's token; removing the app in Slack
does the same. Project channels that post through the workspace stay, and their deliveries fail
with "the Slack workspace is disconnected" until someone chooses *Add to Slack* again. Webhook
channels are unaffected.

### In Kubernetes

Nothing to open: the `hooks` pods only verify Slack's requests, write to the database and queue
work; the workers (and `web`, for *Add to Slack* and the channel list) call `slack.com` on 443,
which the default egress policy allows. A form must open within three seconds of the click, so
it has its own job queue; if the workers are down or badly overloaded, the person is told to try
again.
