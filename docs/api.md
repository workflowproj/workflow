# REST API

Everything the UI does goes through the REST API at `/api/v1`, described by
[`api/openapi.yaml`](../api/openapi.yaml) (OpenAPI 3.1), which every server also publishes at
`/api/v1/openapi.yaml` and `/api/v1/openapi.json`. Generate a client for your language from it,
or use `curl`. AI assistants can use the [MCP server](mcp.md) instead.

## Authentication

Use a personal access token or a service-account token as a bearer token:

```sh
curl -H "Authorization: Bearer $WFM_TOKEN" https://wfm.example.com/api/v1/search?jql=assignee%3DcurrentUser%28%29
```

Scopes: `read` (GET only), `write` (everything except `/admin`), `admin`. The token never has
more access than its owner. Browser sessions use a cookie and must send `X-Requested-With` on
requests that change data.

## Conventions

- Issues are addressed by key (`PLAT-12`; old keys after a project rename still work) or id.
- `PATCH /issues/{key}` changes only the fields you send; send `null` to clear a field. Include
  `version` (from the last read) to avoid overwriting someone else's change — a stale version
  answers 409 `version_conflict`.
- Lists accept `limit` (and `offset` or a `before` cursor where noted).
- Dates are `YYYY-MM-DD`; timestamps are RFC 3339 UTC.
- Descriptions and comments are Markdown. A mention is a link with the `mention` scheme and the
  person's user id, `[@Ada Lovelace](mention:0b6c3a8e-6f0e-4c58-9a51-2f1d7d3c9e10)`: writing one
  through the API notifies them just as the editor does (see
  [Mentions](notifications.md#mentions)). `GET /users?project=PLAT&q=ada` looks up the ids of
  people who can browse a project.

## Errors

Errors are [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem documents:

```json
{
  "status": 422,
  "title": "Unprocessable Entity",
  "code": "validation_failed",
  "detail": "Finish every sub-task first.",
  "errors": [{ "field": "validators[0]", "message": "Finish every sub-task first." }]
}
```

Codes worth handling:

| Code | Status | Meaning |
|---|---|---|
| `invalid` | 400 | a field is invalid; see `errors` |
| `version_conflict` | 409 | the issue changed since you read it |
| `transition_not_available` | 422 | the transition does not start from the issue's current status |
| `transition_not_allowed` | 422 | a board move has no transition to the target status |
| `forbidden` | 403 | missing permission, or the transition's condition is false |
| `screen_invalid` / `screen_required` | 422 | the transition needs screen fields (`/issues/{key}/transitions` lists them) |
| `validation_failed` | 422 | a workflow validator refused the transition |
| `status_mapping_required` | 422 | publishing a workflow or changing a type's workflow removes statuses in use; resend with `statusMapping` |
| `duplicate_key` | 409 | project key in use |
| `project_archived` | 409 | the project is archived, so nothing in it can change until it's restored ([projects.md](projects.md)) |
| `desk_closed` | 409 | the help centre's service project is archived: requests can be read but not replied to |
| `too_large` | 413 | attachment over the size limit |

A query error answers 400 with `position`, the character offset of the problem.

## Common calls

```sh
# Create an issue
curl -X POST $WFM/api/v1/issues -H "Authorization: Bearer $T" -H "Content-Type: application/json" \
  -d '{"projectKey":"PLAT","typeKey":"bug","summary":"Checkout fails on Safari","priority":"high"}'

# What can I do with it, then do it
curl $WFM/api/v1/issues/PLAT-42/transitions -H "Authorization: Bearer $T"
curl -X POST $WFM/api/v1/issues/PLAT-42/transitions -H "Authorization: Bearer $T" \
  -H "Content-Type: application/json" -d '{"transitionId":"start-work"}'

# Search
curl -G $WFM/api/v1/search -H "Authorization: Bearer $T" \
  --data-urlencode 'jql=project = PLAT AND sprint in openSprints() ORDER BY rank'

# The same results as a spreadsheet
curl -G $WFM/api/v1/search/export -H "Authorization: Bearer $T" -o issues.csv \
  --data-urlencode 'jql=project = PLAT AND statusCategory = Done ORDER BY resolved DESC'

# Change many issues at once, then follow it
curl -X POST $WFM/api/v1/bulk-operations -H "Authorization: Bearer $T" -H "Content-Type: application/json" \
  -d '{"action":"transition","jql":"project = PLAT AND labels = wontfix","transition":{"status":"Done"}}'
curl $WFM/api/v1/bulk-operations/$ID -H "Authorization: Bearer $T"
```

A bulk change runs in the background, one issue at a time, as the caller; issues it can't change
are skipped with the reason. See [Search](search.md#change-many-issues-at-once).

## Timeline

`GET /api/v1/timeline?projects=PLAT,OPS&jql=…&doneDays=90` returns what the timeline draws:
epics and standard issues (not sub-tasks) with their dates and parents, the `blocks` dependencies
between them (`sourceKey` blocks `targetKey`), and each project's sprints and releases. Pass
`programme=CHK` instead of `projects` for a programme's initiatives and the team projects you can
browse. One or the other is required: a request without either gets 400. `externalLinks` lists
`blocks` links to unfinished issues the timeline doesn't show, naming the other issue only when
you can browse it. Change dates with `PATCH /issues/{key}` (`startDate`, `dueDate`) and add
dependencies with `POST /issues/{key}/links` (`type: blocks`).

Saved timelines ([timeline.md](timeline.md)) are named groups of projects:

| Endpoint | Does |
|---|---|
| `GET /timeline-views` | Your timelines and the ones shared with everyone |
| `POST /timeline-views` | Saves one: `{"name": "Payments teams", "description": "", "shared": false, "projects": ["PLAT", "WEB"]}` (1–50 project keys, no programmes) |
| `GET /timeline-views/{id}` | One timeline |
| `PUT /timeline-views/{id}` | Changes it (the owner, or an organisation admin for a shared one). Projects you can't browse stay in it |
| `DELETE /timeline-views/{id}` | Deletes it (same rule) |

Each lists only the `projects` you can browse; `hiddenProjects` counts the rest. To draw one, pass
its project keys to `GET /timeline?projects=…`.

## Programmes

A programme's roadmap (`GET /projects/{key}/programme`), its team projects
(`GET`/`POST /projects/{key}/programme/teams`, `DELETE …/teams/{teamKey}`) and the programmes a
project belongs to (`GET /projects/{key}/programmes`). An epic joins an initiative with
`PATCH /issues/{epicKey}` and `parentKey`. See [programmes.md](programmes.md).

## Risks and decisions

The risk register (`GET /projects/{key}/risks`), the decision log (`GET /projects/{key}/decisions`)
and superseding a decision (`POST /issues/{key}/supersede`); turn the section on or off with
`risksDecisions` on `PATCH /projects/{key}`. See [risks-decisions.md](risks-decisions.md).

## Metrics and dashboards

Issue timing (`/issues/{key}/metrics`), sprint burndown and burnup (`/sprints/{id}/report`),
velocity (`/projects/{key}/velocity`), flow metrics (`/metrics/summary`, `/metrics/flow`,
`/metrics/created-resolved`, `/metrics/breakdown`, `/metrics/cycle-time`) and dashboards
(`/dashboards`). See [metrics.md](metrics.md).

## Slack and Mattermost

Project admins manage chat channels with `GET/POST /projects/{key}/chat-channels`,
`PATCH/DELETE /chat-channels/{id}`, `POST /chat-channels/{id}/test` and
`GET /chat-channels/{id}/deliveries`. The webhook URL is write-only. See [chat.md](chat.md).

## Live events

`GET /api/v1/events?project=PLAT` is a [server-sent events](https://html.spec.whatwg.org/multipage/server-sent-events.html)
stream for one project (cookie or token auth); `?projects=PLAT,OPS` follows several (up to
500), and `?projects=*` every project you can browse when the stream opens. The `ready` event
lists the projects followed. Event names are domain events —
`issue.created`, `issue.updated`, `issue.transitioned`, `issue.deleted`, `comment.created`,
`sprint.started`, `sprint.completed`, `release.released`, `board.updated`, `project.updated`
(settings changed, archived or restored), development activity
(`pr.opened`, `commit.pushed`, `deployment.completed`, …) — with data `{type, projectId, issueId, issueKey, actorId}`.
Fetch the resource for its new state. A comment line is sent every 25 seconds to keep proxies
from closing the connection.

## Webhooks and SCIM

Inbound: `/hooks/github/{connection}`, `/hooks/gitlab/{connection}` ([scm.md](scm.md)) and
`/scim/v2` ([identity.md](identity.md#scim-20)). Outbound: [automation.md](automation.md#outbound-webhooks).

## Health and metrics

- `GET /healthz` — liveness; `GET /readyz` — readiness (database reachable).
- Prometheus metrics on `WFM_METRICS_ADDR` (`:9090/metrics`): `wfm_http_requests_total`,
  `wfm_http_request_duration_seconds`, `wfm_jobs_total`, `wfm_job_duration_seconds`,
  `wfm_scm_webhooks_received_total`, `wfm_sse_subscribers`, plus Go runtime and process metrics.
- Traces: set `OTEL_EXPORTER_OTLP_ENDPOINT` to export OpenTelemetry traces (HTTP, SQL, jobs).
