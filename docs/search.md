# Search

Search uses a JQL-like query language. Queries compile to parameterised SQL and are always
limited to projects you can browse. An issue key in a query, as in `parent = PLAT-1` or
`linkedIssues("PLAT-1")`, only matches issues you can browse: a key in a project you can't see
matches nothing, as if it didn't exist. Errors report the character position they refer to,
which the UI highlights.

```
project = PLAT AND status in ("To Do", "In Progress") AND assignee = currentUser()
type = Bug AND priority >= High AND created >= -7d ORDER BY priority DESC, created
text ~ "checkout timeout" AND labels is EMPTY AND sprint in openSprints()
fixVersion = "2026.11" AND statusCategory != Done
```

## Syntax

- Clauses: `field operator value`, combined with `AND`, `OR`, `NOT` and parentheses.
- Lists: `field in (a, b, "c d")`, `field not in (…)`.
- Empty: `field is EMPTY`, `field is not EMPTY` (`NULL` is accepted too).
- Values are bare words or quoted strings (`"In Progress"`); keywords are case-insensitive.
- `ORDER BY field [ASC|DESC], …` — without it, search orders by `created DESC` and boards by
  rank.

## Fields

| Field (aliases) | Operators | Values |
|---|---|---|
| `project` | `=` `!=` `in` `not in` | key (old keys after a rename work), or `programmeProjects("CHK")`: a programme and its team projects ([programmes.md](programmes.md)) |
| `key` (`issuekey`, `issue`) | `=` `!=` `in` `not in` `<` `<=` `>` `>=` | `PLAT-12`; comparisons stay within the project |
| `status` | `=` `!=` `in` `not in` | status name |
| `statusCategory` (`category`) | `=` `!=` `in` `not in` | `"To Do"`, `"In Progress"`, `Done` |
| `type` (`issuetype`) | `=` `!=` `in` `not in` | issue type key or name |
| `kind` (`typeKind`) | `=` `!=` `in` `not in` | `work`, `risk` or `decision`: the issue type's kind ([risks-decisions.md](risks-decisions.md)) |
| `level` (`hierarchyLevel`) | `=` `!=` `<` `>` … | `2` initiatives, `1` epics, `0` standard, `-1` sub-tasks |
| `assignee`, `reporter` | `=` `!=` `in` `not in` `is [not] EMPTY` | email, user id, `currentUser()`, `membersOf("group")` |
| `watcher` | `=` `!=` `in` | as above |
| `priority` | `=` `!=` `in` `<` `<=` `>` `>=` | `Highest`, `High`, `Medium`, `Low`, `Lowest` (ordered) |
| `resolution` | `=` `!=` `in` `is [not] EMPTY` | `Done`, `"Won't Do"`, … or `Unresolved` |
| `labels` (`label`) | `=` `!=` `in` `not in` `is [not] EMPTY` | label |
| `sprint` | `=` `!=` `in` `not in` `is [not] EMPTY` | sprint name or id, `openSprints()`, `futureSprints()`, `closedSprints()` |
| `fixVersion` (`release`, `version`) | `=` `!=` `in` `not in` `is [not] EMPTY` | release name, `releasedVersions()`, `unreleasedVersions()` |
| `deployedTo` | `=` `!=` `in` `not in` `is [not] EMPTY` | environment name (any case): issues a successful deployment there contained (see [scm.md](scm.md#deployments)); `EMPTY` for issues never deployed |
| `parent` | `=` `!=` `in` `is [not] EMPTY` | issue key: the direct parent |
| `epic` (`epicLink`) | `=` `!=` `in` `is [not] EMPTY` | epic key: everything under the epic, sub-tasks included. Epics only: an initiative is not an epic, and an epic has no epic of its own |
| `initiative` | `=` `!=` `in` `is [not] EMPTY` | initiative key: everything under a programme's initiative, in every team project ([programmes.md](programmes.md)) |
| `issueLinkType` | `=` `!=` `in` `not in` `is [not] EMPTY` | `blocks`, `"is blocked by"`, `relates`, `duplicates`, `"is duplicated by"`, `clones`, `"is cloned by"`, `mitigates`, `"is mitigated by"`, `implements`, `"is implemented by"`, `supersedes`, `"is superseded by"` — issues with such a link |
| `summary` (`title`), `description` | `~` `!~` `=` `!=` `is [not] EMPTY` | `~` is a case-insensitive substring match |
| `text` | `~` `!~` | full-text search over summary and description (web-search syntax: `"exact phrase"`, `-exclude`, `or`) |
| `comment` | `~` `!~` | text in comments |
| `created`, `updated`, `resolved`, `due`, `start` | `=` `!=` `<` `<=` `>` `>=` `is [not] EMPTY` | dates (below) |
| `storyPoints` (`points`, `estimate`) | `=` `!=` `<` `<=` `>` `>=` `is [not] EMPTY` | number |
| `originalEstimate` (`timeOriginalEstimate`), `remainingEstimate` (`timeEstimate`) | `=` `!=` `<` `<=` `>` `>=` `is [not] EMPTY` | durations (below); `EMPTY` when never estimated |
| `timeSpent` | `=` `!=` `<` `<=` `>` `>=` `is [not] EMPTY` | durations; the sum of the worklogs, `0` in comparisons and `EMPTY` when none were logged |
| `worklogAuthor` | `=` `!=` `in` `not in` `is [not] EMPTY` | people who logged work (as for `assignee`); `EMPTY` means no work logged |
| `worklogDate` | `=` `!=` `<` `<=` `>` `>=` `is [not] EMPTY` | dates: issues with work done then (`!=` with none done then) |
| `"Time to first response"`, `"Time to resolution"` | `=` `!=` `<` `<=` `>` `>=` `is [not] EMPTY` | service requests' SLA clocks: `breached()`, `running()`, `paused()`, `completed()`, or `remaining("2h")` (below) |
| `"Request type"` (`requestType`) | `=` `!=` `in` `not in` `is [not] EMPTY` | request type name or id; `EMPTY` for issues not shown in the help centre |
| `approval` | `=` `!=` `is [not] EMPTY` | `pending()`, `approved()`, `declined()`, `pendingBy(currentUser())` |
| `participant` | `=` `!=` `in` `not in` `is [not] EMPTY` | people a request is shared with (as for `assignee`) |
| custom fields | depends on type | by key or name (`severity = High`), or `cf[key]`; a name two fields share needs the key |

Custom fields by type: `text`/`url` support `~`, `=`, `is EMPTY`; `number` and `date` support
comparisons; `select` and `multiselect` support `=`, `in`; `user` accepts the user values above;
`checkbox` accepts `true`/`false`; `version` accepts release names. Risks and decisions have
fields with reserved keys, such as `"Risk score"` (`risk_score`) and `"Risk rating"`
(`risk_rating`): `type = risk AND "Risk score" >= 10`.

## Links

Issue functions go with `issue in` (or `key in`):

- `issue in linkedIssues("PLAT-1")` — issues linked to PLAT-1 either way; with a link type,
  `linkedIssues("PLAT-1", "is blocked by")` is what blocks PLAT-1 and
  `linkedIssues("PLAT-1", "blocks")` what PLAT-1 blocks.
- `issue in blockedIssues()` — issues blocked by at least one issue that is not done.
- `issue in blockingIssues()` — issues blocking at least one issue that is not done.
- `issue in descendantsOf("CHK-1")` — everything below an issue: its children, theirs and theirs.

```
sprint in openSprints() AND issue in blockedIssues()          blocked sprint work
epic = PLAT-1 AND statusCategory != Done                       what's left in an epic
initiative = CHK-1 AND statusCategory != Done                  what's left for an initiative, across teams
issue in linkedIssues("PLAT-42", "is blocked by") AND statusCategory != Done
issue in linkedIssues("PLAT-40", "is mitigated by")           the work mitigating a risk
kind = decision AND issueLinkType = "is superseded by"         decisions that were replaced
```

## Service desk

Service requests have SLA clocks (see [service-desk.md](service-desk.md#slas)). Compare a clock
with a state — `breached()` (past its goal, running or stopped), `running()`, `paused()` or
`completed()` (stopped, met or missed) — or its time left with `remaining()`: working time in
the goal's calendar, so `< remaining("2h")` matches clocks with less than two working hours
left (a paused clock by what it has left), and `> remaining("0m")` leaves out clocks already
past their goal. Units are `m`, `h`, `d` (24 hours) and `w`. `IS EMPTY` matches requests
without that SLA.

```
"Time to first response" = breached() AND assignee is EMPTY
"Time to resolution" < remaining("2h") AND "Time to resolution" > remaining("0m")
"Request type" = "Get IT help" AND approval = pendingBy(currentUser())
participant = currentUser() OR reporter = currentUser()
resolution = Unresolved ORDER BY "Time to resolution" ASC
```

## Durations

Time tracking fields take durations as in the issue view: `30m`, `2h`, `1d`, `1w`, or several
units in quotes (`"1d 4h"`). A day and a week are the working day and week
(`WFM_TIME_HOURS_PER_DAY`, `WFM_TIME_DAYS_PER_WEEK`; 8 hours and 5 days by default), and a bare
number is minutes. See [time-tracking.md](time-tracking.md).

```
remainingEstimate > 4h AND sprint in openSprints()
timeSpent >= "1d 2h" ORDER BY timeSpent DESC
worklogAuthor = currentUser() AND worklogDate >= startOfWeek()
originalEstimate is EMPTY AND statusCategory != Done
```

## Dates

- Absolute: `"2026-11-01"` or `"2026-11-01 14:30"`.
- Relative to now: `-7d`, `"+2w"`, `-12h`, `-30m`, `-1M`, `-1y` (units `m` minutes, `h` hours,
  `d` days, `w` weeks, `M` months, `y` years).
- Functions: `now()`, `startOfDay()`, `endOfDay()`, `startOfWeek()`, `endOfWeek()`,
  `startOfMonth()`, `endOfMonth()`, `startOfYear()`, `endOfYear()`.

## Ordering

`ORDER BY` accepts `rank`, `key`, `created`, `updated`, `resolved`, `due`, `start`, `priority`,
`summary`, `status`, `assignee`, `storyPoints`, `type`, `originalEstimate`, `remainingEstimate`,
`timeSpent`, `"Time to first response"` and `"Time to resolution"` (soonest breach first; stopped
clocks and issues without the SLA last).

## Archived projects

Search leaves out archived projects, so saved filters and issue-list gadgets do too. An archived
project's own **Issues** tab still lists its issues, and the API searches archived projects with
`includeArchived=true`. See [projects.md](projects.md).

## Saved filters

Save any query as a filter (Issues → Save). Shared filters are visible to everyone; only the
owner (or an organisation admin) can change or delete them. Boards and scheduled automation
rules use the same query language.

## Change many issues at once

Tick issues in the results to change them together: a click and a shift-click pick a range, `x`
ticks the focused row, and the header checkbox ticks every loaded issue. Once every loaded issue
is ticked, **Select all N matching** picks every issue the search matches, up to 1,000. The bar
above the results then offers:

- **Edit**: priority, assignee, due date, labels to add and labels to remove (each issue's other
  labels stay), and, when every issue is in one project, its sprint and a fix version to add or
  remove. Only what you change is changed.
- **Change status**: moves each issue into a status by name, with the first transition its
  workflow allows into it, so issues of different workflows can move together. Issues already in
  that status are left alone. An optional comment is added to each issue moved; it also fills in a
  transition screen that only asks for a comment.
- **Delete**: deletes the issues with their sub-tasks. Deleting more than 50 asks you to type the
  number first.

The change runs in the background, one issue at a time, as you: each issue gets the same
permission checks, validation, history ("Ada via bulk change") and events as changing it by hand,
and webhooks and automation rules run as usual. An issue that can't be changed (you may not edit
it, its workflow has no way into the status, a sub-task can't change sprint on its own, the
transition needs a field, or its project is [archived](projects.md)) is skipped with the reason,
and the rest carry on. A parent is changed
before its sub-tasks, so sub-tasks follow their parent into a sprint.

A progress window shows how far it has got, with **Stop** (the issues done so far stay done). You
can close it: the change carries on, and the search page offers to show it again. When it
finishes it lists the skipped issues and why. You have one bulk change running at a time, and the
whole change is one entry in the audit log (`issue.bulk_change`).

**Send notifications** is on by default: watchers and assignees hear about each change as usual.
Admins of every project involved (or organisation admins) can turn it off for a clean-up nobody
needs to hear about: no notifications, emails or chat messages. Webhooks, automation rules and
help centre customers' emails still go out, and webhook payloads carry `"quiet": true` in `data`.

## Export to CSV

**Export CSV** above the results downloads every issue the search matches, in its order, as a
spreadsheet: key, project, type, summary, status, status category, priority, assignee, reporter,
labels, sprint, fix versions, story points, start date, due date, created, updated, resolved and
parent. The file is UTF-8 with a byte order mark and CRLF line endings, so Excel opens it as is;
lists are separated by `; `, times are RFC 3339 in UTC, and a value starting with `=`, `+`, `-` or
`@` is prefixed with `'` so a spreadsheet doesn't run it as a formula.

An export holds at most 10,000 issues (`WFM_EXPORT_MAX_ROWS`); narrow the search for more. Like
search, it leaves out archived projects, except from an archived project's own **Issues** tab.

## API

`GET /api/v1/search?jql=…&limit=50&offset=0` returns `{issues, total, limit, offset}`;
`GET /api/v1/search/fields` returns the fields, operators and functions for autocomplete, and
`limits` (the most issues an export or a bulk change can cover).
A query error answers 400 with `position` (character offset) and a message.

`GET /api/v1/search/export?jql=…` streams the CSV; a read-only token is enough. A query matching
too many issues answers 422 `too_many` before anything is sent. `includeArchived=true` exports
archived projects' issues too, as it searches them in `GET /api/v1/search`.

`POST /api/v1/bulk-operations` starts a bulk change and answers 202 with it:

```json
{"action": "edit", "jql": "project = PLAT AND labels = old", "notify": true,
 "edit": {"labelsAdd": ["new"], "labelsRemove": ["old"], "assigneeId": null}}
```

Give `issueKeys` or `jql`; `action` is `edit` (with `edit`; `null` clears a field), `transition`
(with `transition: {status, comment}`) or `delete`. `GET /api/v1/bulk-operations/{id}` reports
`status` (`running`, `done`, `cancelled`, `failed`), `total`, `processed`, `succeeded`, `skipped`
and `problems` (`issueKey`, `code`, `message`); `POST …/cancel` stops it, and
`GET /api/v1/bulk-operations` lists your last ten. A change covers at most 1,000 issues (422
`too_many`); a second one while one is running answers 409 `bulk_in_progress`.
