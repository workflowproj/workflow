# Projects: archive, restore and delete

When a project's work is finished, archive it rather than delete it. An archived project is
read-only: its issues, boards and reports stay readable, but nothing in it can change and it
leaves the places people pick projects from. Restoring it brings everything back as it was.
Deleting a project is permanent.

## Archiving a project

Project administrators archive a project from **Project settings → General → Danger zone →
Archive project**. The dialog lists what archiving does. An organisation admin can archive any
project they can see.

## What changes while it's archived

| Area | While the project is archived |
|---|---|
| Lists and pickers | It leaves the sidebar, the **Projects** list and every project picker. **Projects → Archived** lists the archived projects you can browse, with who archived them and when. |
| Reading | Anyone who could browse it still can: issues, boards, backlog, timeline, reports, releases, risks and decisions, and the [licence register](licences.md). A banner says it's archived, and each issue says it's read-only. |
| Changes | Nothing in it changes, for anyone, organisation admins included: issues, comments, work logs, links, attachments, watchers, sprints, releases, boards, members, settings, workflows, automation rules, webhooks, chat channels and licences. A link is refused when either end is in an archived project. The API answers `409 project_archived`. |
| Search | Search, saved filters and issue-list gadgets leave it out. The project's own **Issues** tab still lists its issues (`includeArchived`). Dashboard charts that name it still include it. A [bulk change](search.md#change-many-issues-at-once) skips its issues (`project_archived`). |
| Saved timelines | They keep it but don't show it, and say how many archived projects are left out. It shows again when restored. Editing a saved timeline keeps it too. |
| Programmes | An archived team stays in its programme, and can't be taken out of it until it is restored. Its work still counts towards initiative progress, and so does work linked to risks and decisions. An archived programme can't gain or lose teams, and an archived project can't be added as a team. |
| Automation | Scheduled rules don't run. Rules on events don't run either, because nothing in the project changes. |
| Service desk | Its help centre leaves the list and takes no new requests. Customers can still read their requests, which say "This help centre is closed", but can't reply, attach files or decide approvals (`409 desk_closed`). Nobody is notified of SLA breaches. |
| Git | Commits, branches, pull requests and smart commits that name its issues aren't linked to them. |
| Jira import | Runs into it are refused until it's restored. |

One thing still changes an archived project's issues: when an organisation admin publishes a
new version of a shared workflow, issues in archived projects move to it like everyone else's,
so none are left on an old version.

## Restoring a project

Project administrators restore a project with **Restore**: in the banner, in **General**
settings, or in **Projects → Archived**. It goes back into lists, pickers and search, and can
be changed again.

Nothing missed while it was archived is replayed on restore:

- Scheduled rules wait for their next scheduled run.
- SLA breaches that happened meanwhile aren't notified.
- Git activity from that time stays unlinked.

## Deleting a project

Project administrators delete a project from **General** settings, archived or not. Deleting
removes its issues, boards, sprints, releases, workflows and automation, and cannot be undone.

## API

| Call | What it does |
|---|---|
| `POST /projects/{key}/archive` | Archive (project administrators). Archiving an archived project changes nothing. |
| `POST /projects/{key}/restore` | Restore (project administrators). Restoring an active project changes nothing. |
| `GET /projects?archived=true` | The archived projects you can browse. Without it, `GET /projects` lists active projects only. |
| `GET /search?includeArchived=true` | Search archived projects too. |
| `GET /search/export?includeArchived=true` | Export archived projects' issues to CSV too. |
| `DELETE /projects/{key}` | Delete, archived or not. |

- A `Project` has `archivedAt`, `archivedBy` and `canRestore`. While it's archived, its
  `myPermissions` is only `project.browse`.
- An issue's `project.archived` says its project is archived.
- A saved timeline's `archivedProjects` counts the archived projects it keeps but doesn't show.
- A portal request's `closed` says its help centre is closed.
- Archiving and restoring write `project.archive` and `project.restore` audit events, and send a
  `project.updated` live event ([api.md](api.md#live-events)), so open pages refresh.
