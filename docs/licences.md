# Software licences

A project can keep a **register of the software it pays for**: what each licence costs, how many
seats were bought and who uses them, the contract behind it and when it renews. The **Licences**
page in the sidebar shows the registers of every project you can see in one list.

Licences are records of their own, not issues: they have no workflow, never appear on boards, in
sprints or in search, and are not counted by reports.

## Turning it on

Project settings → General → **Licences** turns the register on or off. It is off in new
projects.

- **On** adds a **Licences** tab to the project, and the **Licences** page appears in the
  sidebar of everyone who can see the project.
- **Off** hides the tab and takes the project's licences out of the all-projects page. Nothing is
  deleted: turning it on again brings the register back as it was.

A common setup is one project for the register (say *IT Operations*), or one per department that
buys its own software.

## What a licence records

| | |
|---|---|
| **Name**, **vendor**, **notes** | Notes are Markdown. |
| **Licensed to** | **Named users**: seats for named people. **Floating**: a number of people at the same time. **Site**: everyone, with no seats to count. |
| **Seats purchased** | For named and floating licences. |
| **Seats in use** | Named licences: the number of [seat holders](#seat-holders). Floating licences: a figure you enter, e.g. peak concurrent use from the licence server. |
| **Cost**, **currency** | The price of one billing period, **per seat** or **in total**, in a three-letter currency code (`USD`, `EUR`, `GBP`, …). |
| **Billed** | Monthly, quarterly, annually, or once (a one-time purchase). |
| **Status** | Active, trial, cancelled or expired. Only **active** and **trial** licences count towards seats and costs. |
| **Start**, **end** and **renewal dates** | |
| **Renews by itself**, **notice period** | For contracts that renew unless cancelled: how many days ahead the vendor must be told. |
| **Owner** | Who is [reminded](#renewal-reminders) before the renewal. |
| **Cost centre**, **PO or contract number**, **contract link** | The link opens the contract wherever you keep it. |
| **Licence key** | Stored encrypted; see [licence keys](#licence-keys). |

### What is worked out

| Figure | How |
|---|---|
| **Cost per year** | The cost of a period (× seats purchased when priced per seat) × 12 for monthly, × 4 for quarterly, × 1 for annual billing. |
| **One-time cost** | A one-time purchase is shown on its own and is never part of the yearly figure. |
| **Unused seats** and what they cost | Seats purchased less seats in use, and that share of the yearly cost. Not known for a floating licence without a seats-in-use figure. |
| **Notice by** | The renewal date less the notice period, for licences that renew by themselves. |

Totals are **per currency**. Nothing is converted: a register in pounds, euros and dollars shows
three totals, the largest first.

## Seat holders

A licence for named users lists who holds each seat: a person with an account, or anyone else by
name (and, optionally, email address) such as a contractor. A person can hold one seat of a
licence, and there can never be more holders than seats purchased: free a seat or buy more first.
The seat count cannot be lowered below the number of holders, and a licence cannot change to
floating or site while people hold seats.

Deleting someone's account frees their seats.

**Licences → Seats I hold** lists the licences you hold a seat of across projects.

## Files, comments and history

Open a licence to find three more sections under its details.

**Files** keeps documents with the licence: the signed contract, quotes, invoices. People who
manage licences attach and remove them; anyone who can see the licence can download them. A file
can be as large as an issue attachment (`WFM_ATTACHMENT_MAX_MB`, 25 MB unless changed) and is
stored in the same place. Files are always downloaded, never opened in the browser. Deleting a
licence, or its project, deletes its files.

**Comments** are for the discussion around a licence: whether to renew, what the vendor
quoted, who still needs a seat. Anyone who can comment on issues in the project can comment on
its licences, in Markdown, and edit or delete their own comments; people who manage licences
can delete any comment. The licence's **owner** is notified of each new comment (not of their
own).

**History** lists what happened to the licence, newest first, with who did it: when it was
added, every edit field by field (*Status: Active → Trial*, *Seats purchased: 10 → 12*), seats
given and taken back, files attached and removed. Notes are recorded as *edited* without their
text, and a licence key only as *set* or *removed*, never its value. People who manage licences
also see who revealed the key. The history is read from the audit log, so it cannot be edited.

## Licence keys

A licence key is stored encrypted, like the server's other secrets. It is never part of a
licence in the app, the API, the CSV export or the MCP tools: those only say that a key is stored
and show its last four characters.

**Reveal**, on the licence, shows the key to people with the *Manage software licences*
permission. Each reveal is recorded in the audit log (`licence.key.reveal`) with who looked.
Access tokens and connected apps cannot reveal keys.

## Who can do what

| | Needs |
|---|---|
| See a project's licences, their costs, seat holders and contract details | being able to browse the project |
| Read a licence's comments and history, download its files | being able to browse the project |
| Comment on a licence; edit or delete your own comments | the `issue.comment` permission in the project |
| Add, edit and delete licences, assign and free seats, attach and remove files, delete anyone's comment, set and reveal keys | the `licence.manage` permission in the project |
| Turn the register on or off | `project.admin` |

`licence.manage` (*Manage software licences*) is a permission of its own, so someone can look
after licences without being a project administrator: give them a custom role that has it
(Admin → Roles). The built-in **admin** role has it, and so does every custom role that had
`project.admin` when this feature was installed.

Anyone who can see a project sees what its licences cost. Keep a register that should stay
private in a **private** project.

Every change is in the audit log: `licence.create`, `licence.update`, `licence.delete`,
`licence.seat.assign`, `licence.seat.remove`, `licence.attachment.add`, `licence.attachment.remove`,
`licence.key.reveal` and `project.licences`. A `licence.update` entry lists each field that
changed, from and to.

## The Licences page

The page lists the licences of every project you can browse that has the register on (archived
projects are left out), with:

- tiles for the **cost per year** per currency, **seats used** of purchased, what **unused
  seats** cost per year, and how many licences **renew in the next 60 days**; the tiles total
  whatever the filters show;
- filters for project, status, type, vendor, *renewing in 60 days* and *seats I hold*, and a
  search box;
- grouping by project or by vendor, with each group's yearly cost;
- **Export CSV**: one row per licence with every figure above, never the keys.

A renewal that is close is flagged in the list: *Renews in 24 days*, or *Notice due in 10 days*
for a licence that renews by itself.

## Renewal reminders

A licence's **owner** is reminded **60, 30 and 7 days** before the renewal date, or, for a
licence that renews by itself, before the last day to give notice. Each reminder is sent once; a
licence added late gets the nearest one. Changing the renewal date starts over.

A reminder is a notification in the app that opens the licence. How else it reaches the owner
is theirs to choose, like any other notification: **Profile → Email notifications → Licences**
is *immediately* (an email per reminder, the default), *daily digest* (a **Licences** section at
the end of the digest) or *off*, and **Pause all** stops the emails. With
[the Slack app](chat.md#the-slack-app) connected, reminders are also sent as a direct message
unless the owner turns *Licences* off under **Profile → Slack notifications**. Comments on a
licence reach its owner the same way. See [notifications](notifications.md).

Reminders are only for active and trial licences, and stop while the project is archived, the
register is off, or the owner can no longer see the project.

## Archived projects

An [archived project](projects.md)'s register can still be read from its Licences tab, keys,
files, comments and history included, and cannot be changed (`409 project_archived`). Its licences leave the all-projects
page and its owners are not reminded.

## API

| | |
|---|---|
| `PATCH /api/v1/projects/{key}` with `{"licences": true}` | turn the register on or off |
| `GET`, `POST /api/v1/projects/{key}/licences` | a project's licences with their totals; add one |
| `GET`, `PATCH`, `DELETE /api/v1/licences/{id}` | one licence with its seat holders; `PATCH` changes only the fields sent, and `null` clears a date, the owner or a seat count |
| `POST /api/v1/licences/{id}/seats`, `DELETE /api/v1/licences/{id}/seats/{seatId}` | seat holders: `{"userId": …}` or `{"name": …, "email": …}` |
| `POST /api/v1/licences/{id}/key/reveal` | the key, for signed-in people with `licence.manage` |
| `GET`, `POST /api/v1/licences/{id}/comments`, `PATCH`, `DELETE /api/v1/licences/{id}/comments/{commentId}` | comments: `{"body": "Markdown"}` |
| `POST /api/v1/licences/{id}/attachments` | attach a file (`multipart/form-data`, part `file`) |
| `GET`, `DELETE /api/v1/licence-attachments/{attachmentId}` | download or remove a file |
| `GET /api/v1/licences/{id}/history` | what happened to the licence, newest first |
| `GET /api/v1/licences` | every project's licences: `projects`, `status`, `model`, `vendor`, `holderId`, `renewingWithin` |
| `GET /api/v1/licences/export` | the same list as CSV |

A single licence also carries its `attachments` and a `commentCount`.

The [MCP server](mcp.md) has tools for assistants: `list_licences` and `get_licence` read the
registers, and `create_licence`, `update_licence`, `assign_licence_seat`, `remove_licence_seat`
and `comment_on_licence` change them with the same permissions as the app. None of them takes
or returns a licence key.

```sh
curl -X POST https://workflow.example.com/api/v1/projects/IT/licences \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"name": "Figma Professional", "vendor": "Figma", "model": "named", "seatsPurchased": 12,
       "cost": 15, "currency": "USD", "costBasis": "per_seat", "billingPeriod": "monthly",
       "renewalDate": "2027-01-05", "autoRenew": true, "noticeDays": 14}'
```

## What it does not do

It is a register, not a procurement or asset-management system: no currency conversion, budgets
or approvals, no invoices or payments, and no discovery of installed software. Comments on a
licence have no mentions, and licences have no watchers: only the owner is notified.
