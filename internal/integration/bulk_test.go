package integration

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// bulk starts a bulk change, runs it to the end and returns the finished operation.
func (c *Client) bulk(body obj) obj {
	c.e.t.Helper()
	var op obj
	c.must("POST", "/api/v1/bulk-operations", body, 202, &op)
	eq(c.e.t, str(op, "status"), "running", "a new bulk change is running")
	c.e.DrainJobs()
	c.get("/api/v1/bulk-operations/"+str(op, "id"), &op)
	return op
}

// skips lists a bulk change's skipped issues as "KEY code".
func skips(op obj) []string {
	var out []string
	for _, p := range op["problems"].([]any) {
		m := p.(obj)
		out = append(out, str(m, "issueKey")+" "+str(m, "code"))
	}
	slices.Sort(out)
	return out
}

func labelsOf(i obj) []string {
	var out []string
	for _, l := range i["labels"].([]any) {
		out = append(out, l.(string))
	}
	slices.Sort(out)
	return out
}

func count(m obj, k string) int {
	f, _ := m[k].(float64)
	return int(f)
}

func TestBulkEdit(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada")
	mel := e.login("mel@example.com", "Mel")
	ada.createProject("BLK", "scrum")
	ada.createProject("OTH", "kanban")
	ada.must("POST", "/api/v1/projects", obj{"key": "PRIV", "name": "Private", "template": "kanban", "access": "private"}, 201, nil)
	var sprints []obj
	ada.get("/api/v1/projects/BLK/sprints", &sprints)
	sprint := str(sprints[0], "id")
	rel := str(ada.release("BLK", obj{"name": "2.0"}), "id")

	ada.createIssue("BLK", "story", "One", obj{"labels": []string{"keep", "old"}})
	ada.createIssue("BLK", "story", "Two", obj{"labels": []string{"old"}})
	ada.createIssue("BLK", "subtask", "Three", obj{"parentKey": "BLK-1"})
	ada.createIssue("OTH", "task", "Elsewhere", nil)
	ada.createIssue("PRIV", "task", "Secret", nil)

	// The issues must exist and be visible; a change needs something to change.
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"BLK-1", "NOPE-9"}, "edit": obj{"priority": "high"}}, 400, nil)
	mel.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"PRIV-1"}, "edit": obj{"priority": "high"}}, 400, nil)
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"BLK-1"}, "edit": obj{}}, 400, nil)
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"BLK-1"}, "edit": obj{"priority": "urgent"}}, 400, nil)
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "edit": obj{"priority": "high"}}, 400, nil)
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"BLK-1"}, "jql": "project = BLK", "edit": obj{"priority": "high"}}, 400, nil)
	// Sprints and fix versions belong to one project.
	r := ada.do("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"BLK-1", "OTH-1"}, "edit": obj{"sprintId": sprint}})
	eq(t, r.Status, 422, "sprint across projects")
	eq(t, str(r.JSON(), "code"), "mixed_projects", "mixed projects code")
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"OTH-1"}, "edit": obj{"releaseIdsAdd": []string{rel}}}, 400, nil)

	// One change to three issues, the sub-task listed first: parents are changed first, so the
	// sub-task follows its parent into the sprint.
	op := ada.bulk(obj{"action": "edit", "issueKeys": []string{"BLK-3", "BLK-1", "BLK-2"}, "edit": obj{
		"priority": "high", "assigneeId": mel.id(), "sprintId": sprint, "labelsAdd": []string{"new"}, "labelsRemove": []string{"old"}, "releaseIdsAdd": []string{rel},
	}})
	eq(t, str(op, "status"), "done", "finished")
	eq(t, count(op, "total"), 3, "total")
	eq(t, count(op, "processed"), 3, "processed")
	eq(t, count(op, "succeeded"), 3, "succeeded")
	eq(t, count(op, "skipped"), 0, "skipped")
	eq(t, str(ada.issue("BLK-3"), "sprintId"), sprint, "the sub-task followed its parent")
	eq(t, str(op, "edit", "priority"), "high", "the change is echoed")
	first := op
	for _, k := range []string{"BLK-1", "BLK-2"} {
		i := ada.issue(k)
		eq(t, str(i, "priority"), "high", k+" priority")
		eq(t, str(i, "assignee", "email"), "mel@example.com", k+" assignee")
		eq(t, str(i, "sprintId"), sprint, k+" sprint")
		eq(t, len(i["releases"].([]any)), 1, k+" fix version")
	}
	sameStrings(t, labelsOf(ada.issue("BLK-1")), []string{"keep", "new"}, "other labels are kept")
	sameStrings(t, labelsOf(ada.issue("BLK-2")), []string{"new"}, "label swapped")
	// A sub-task can't change sprint on its own: it is skipped with the reason, and left exactly
	// as it was.
	var next obj
	ada.must("POST", "/api/v1/projects/BLK/sprints", obj{}, 201, &next)
	op = ada.bulk(obj{"action": "edit", "issueKeys": []string{"BLK-3"}, "edit": obj{"sprintId": str(next, "id"), "priority": "low"}})
	sameStrings(t, skips(op), []string{"BLK-3 invalid"}, "the sub-task is skipped")
	if msg := str(op["problems"].([]any)[0].(obj), "message"); msg != "Sub-tasks follow their parent's sprint." {
		t.Fatalf("problem message %q", msg)
	}
	sub := ada.issue("BLK-3")
	eq(t, str(sub, "priority"), "high", "the skipped issue is unchanged")
	eq(t, str(sub, "sprintId"), sprint, "still in its parent's sprint")

	// The history says it was a bulk change; one audit event covers the whole change.
	var hist []obj
	ada.get("/api/v1/issues/BLK-1/history", &hist)
	vias := map[string]string{}
	for _, h := range hist {
		vias[str(h, "field")] = str(h, "via")
	}
	eq(t, vias["priority"], "bulk change", "history via")
	var audits int
	if err := e.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action = 'issue.bulk_change' AND target_id = $1`, str(first, "id")).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	eq(t, audits, 1, "one audit event")

	// Only the person who made a change can see it.
	mel.must("GET", "/api/v1/bulk-operations/"+str(first, "id"), nil, 404, nil)
	mel.must("POST", "/api/v1/bulk-operations/"+str(first, "id")+"/cancel", nil, 404, nil)
	var mine []obj
	mel.get("/api/v1/bulk-operations", &mine)
	eq(t, len(mine), 0, "mel has no bulk changes")
	ada.get("/api/v1/bulk-operations", &mine)
	eq(t, len(mine), 2, "ada's bulk changes")
	eq(t, str(mine[1], "id"), str(first, "id"), "newest first")

	// Each issue is checked as the person: an assignee who can't see the project is refused for
	// that issue only; a viewer can't edit at all.
	op = ada.bulk(obj{"action": "edit", "issueKeys": []string{"OTH-1", "PRIV-1"}, "edit": obj{"assigneeId": mel.id()}})
	sameStrings(t, skips(op), []string{"PRIV-1 invalid"}, "mel can't be assigned in PRIV")
	eq(t, str(ada.issue("OTH-1"), "assignee", "email"), "mel@example.com", "assigned where mel has access")
	vic := e.login("vic@example.com", "Vic")
	ada.must("POST", "/api/v1/projects/BLK/members", obj{"userId": vic.id(), "roleKey": "viewer"}, 201, nil)
	op = vic.bulk(obj{"action": "edit", "issueKeys": []string{"BLK-1", "OTH-1"}, "edit": obj{"assigneeId": nil}})
	sameStrings(t, skips(op), []string{"BLK-1 forbidden"}, "a viewer can't edit")
	if ada.issue("OTH-1")["assignee"] != nil {
		t.Fatal("unassigning OTH-1 failed")
	}

	// A query picks the issues; too many is refused before anything changes.
	op = ada.bulk(obj{"action": "edit", "jql": "project = BLK AND type = story", "edit": obj{"dueDate": "2027-03-01"}})
	eq(t, count(op, "succeeded"), 2, "query matched the stories")
	eq(t, str(op, "jql"), "project = BLK AND type = story", "query kept")
	eq(t, str(ada.issue("BLK-2"), "dueDate"), "2027-03-01", "due date")
	e.App.Bulk.Max = 2
	r = ada.do("POST", "/api/v1/bulk-operations", obj{"action": "edit", "jql": "project = BLK", "edit": obj{"priority": "low"}})
	eq(t, r.Status, 422, "too many by query")
	eq(t, str(r.JSON(), "code"), "too_many", "too many code")
	r = ada.do("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"BLK-1", "BLK-2", "BLK-3"}, "edit": obj{"priority": "low"}})
	eq(t, r.Status, 422, "too many by key")
	e.App.Bulk.Max = 1000
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "jql": "project = NOPE", "edit": obj{"priority": "low"}}, 400, nil)
}

func TestBulkTransitionAndDelete(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada")
	ada.createProject("KAN", "kanban")
	ada.createProject("BUG", "bug_tracking")
	ada.createIssue("KAN", "task", "Kanban task", nil)
	ada.createIssue("KAN", "task", "Already done", nil)
	ada.transition("KAN-2", "done", 200)
	ada.createIssue("BUG", "task", "Simple flow", nil)
	ada.createIssue("BUG", "bug", "Still open", nil)
	ada.createIssue("BUG", "bug", "Waiting for QA", nil)
	for _, tr := range []string{"triage", "start-work", "ready-for-qa"} {
		ada.transition("BUG-3", tr, 200)
	}

	// Issues of different workflows move into the status of that name; one already there is
	// left alone; one with no way there, or whose way needs a screen, is skipped with the reason.
	op := ada.bulk(obj{"action": "transition", "jql": "project in (KAN, BUG) AND type != bug", "transition": obj{"status": "Done"}})
	eq(t, count(op, "succeeded"), 3, "moved or already there")
	for _, k := range []string{"KAN-1", "KAN-2", "BUG-1"} {
		eq(t, str(ada.issue(k), "status", "name"), "Done", k+" status")
	}
	var hist []obj
	ada.get("/api/v1/issues/KAN-2/history", &hist)
	statusChanges := 0
	for _, h := range hist {
		if str(h, "field") == "status" {
			statusChanges++
		}
	}
	eq(t, statusChanges, 1, "an issue already in the status isn't moved again")

	op = ada.bulk(obj{"action": "transition", "issueKeys": []string{"BUG-2", "BUG-3"}, "transition": obj{"status": "Closed"}})
	sameStrings(t, skips(op), []string{"BUG-2 transition_not_available", "BUG-3 screen_required"}, "skipped transitions")
	// A comment satisfies a screen that only needs one.
	op = ada.bulk(obj{"action": "transition", "issueKeys": []string{"BUG-2"}, "transition": obj{"status": "Won't Fix", "comment": "Not reproducible"}})
	eq(t, count(op, "succeeded"), 1, "won't fix with a comment")
	eq(t, str(ada.issue("BUG-2"), "status", "name"), "Won't Fix", "status")
	var comments []obj
	ada.get("/api/v1/issues/BUG-2/comments", &comments)
	eq(t, str(comments[0], "body"), "Not reproducible", "the comment is posted")
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "transition", "issueKeys": []string{"BUG-2"}, "transition": obj{"status": " "}}, 400, nil)

	// Deleting a parent with its sub-task listed after it: the sub-task is already gone.
	ada.createIssue("KAN", "story", "Parent", nil)
	ada.createIssue("KAN", "subtask", "Child", obj{"parentKey": "KAN-3"})
	op = ada.bulk(obj{"action": "delete", "issueKeys": []string{"KAN-3", "KAN-4", "KAN-1"}})
	eq(t, count(op, "succeeded"), 3, "deleted")
	for _, k := range []string{"KAN-1", "KAN-3", "KAN-4"} {
		ada.must("GET", "/api/v1/issues/"+k, nil, 404, nil)
	}
	// Members can't delete issues: skipped, not deleted.
	mel := e.login("mel@example.com", "Mel")
	op = mel.bulk(obj{"action": "delete", "issueKeys": []string{"KAN-2"}})
	sameStrings(t, skips(op), []string{"KAN-2 forbidden"}, "a member can't delete")
	ada.issue("KAN-2")
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "archive", "issueKeys": []string{"BUG-1"}}, 400, nil)
}

func TestBulkQuiet(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada")
	mel := e.login("mel@example.com", "Mel")
	ada.createProject("QT", "kanban")
	rcv := newReceiver(t)
	ada.must("POST", "/api/v1/webhooks", obj{"projectKey": "QT", "name": "CI", "url": rcv.URL, "events": []string{"issue.updated", "issue.transitioned"}}, 201, nil)
	ada.must("POST", "/api/v1/projects/QT/automation-rules", obj{"name": "Tag shipped", "trigger": obj{"type": "issue.transitioned", "toStatus": "Done"},
		"actions": []obj{{"type": "add_label", "label": "shipped"}}}, 201, nil)
	ada.createIssue("QT", "task", "Loud", nil)
	ada.createIssue("QT", "task", "Quiet", nil)
	e.DrainJobs()

	unread := func() int {
		var notes struct {
			Unread int `json:"unread"`
		}
		mel.get("/api/v1/notifications", &notes)
		return notes.Unread
	}

	// Turning notifications off is for admins of every project involved.
	mel.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"QT-1"}, "notify": false, "edit": obj{"priority": "low"}}, 403, nil)

	// With notifications on, assigning tells the assignee.
	ada.bulk(obj{"action": "edit", "issueKeys": []string{"QT-1"}, "edit": obj{"assigneeId": mel.id()}})
	before := unread()
	if before == 0 {
		t.Fatal("an assignment in a bulk change should notify the assignee")
	}
	// With them off, nobody is told; webhooks still fire and rules still run.
	hooks := len(rcv.events())
	op := ada.bulk(obj{"action": "edit", "issueKeys": []string{"QT-2"}, "notify": false, "edit": obj{"assigneeId": mel.id()}})
	eq(t, op["notify"], false, "notify off")
	eq(t, str(ada.issue("QT-2"), "assignee", "email"), "mel@example.com", "assigned quietly")
	eq(t, unread(), before, "no notification")
	ada.bulk(obj{"action": "transition", "issueKeys": []string{"QT-1", "QT-2"}, "notify": false, "transition": obj{"status": "Done"}})
	eq(t, unread(), before, "no notification for the transitions")
	sameStrings(t, labelsOf(ada.issue("QT-2")), []string{"shipped"}, "the rule ran")
	if got := len(rcv.events()); got < hooks+3 {
		t.Fatalf("webhooks: got %d deliveries, want at least %d (%v)", got, hooks+3, rcv.events())
	}
	quiet := 0
	for _, d := range rcv.got {
		if d.Event == "issue.transitioned" {
			if !bytes.Contains(d.Body, []byte(`"quiet": true`)) {
				t.Fatalf("a quiet change's webhook data says so: %s", d.Body)
			}
			quiet++
		}
	}
	eq(t, quiet, 2, "both transitions delivered")

	// Nor is anyone told of a mention in a quiet change's comment; with notifications on, the mention is heard.
	ada.createIssue("QT", "task", "Quiet mention", nil)
	ada.createIssue("QT", "task", "Loud mention", nil)
	e.DrainJobs()
	hello := "Shipped, [@Mel](mention:" + mel.id() + ")"
	op = ada.bulk(obj{"action": "transition", "issueKeys": []string{"QT-3"}, "notify": false, "transition": obj{"status": "Done", "comment": hello}})
	eq(t, count(op, "succeeded"), 1, "moved quietly with a comment")
	eq(t, unread(), before, "no notification for a quiet mention")
	op = ada.bulk(obj{"action": "transition", "issueKeys": []string{"QT-4"}, "transition": obj{"status": "Done", "comment": hello}})
	eq(t, count(op, "succeeded"), 1, "moved with a comment")
	eq(t, unread(), before+1, "a mention in a bulk change's comment notifies")
}

// An archived project is read-only: a bulk change skips its issues and says why, and leaves
// them out of "all matching".
func TestBulkArchived(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada")
	ada.createProject("ARC", "kanban")
	ada.createProject("LIVE", "kanban")
	ada.createIssue("ARC", "task", "Shelved", nil)
	ada.createIssue("LIVE", "task", "Current", nil)
	ada.must("POST", "/api/v1/projects/ARC/archive", nil, 200, nil)

	for _, body := range []obj{
		{"action": "edit", "edit": obj{"priority": "high"}},
		{"action": "transition", "transition": obj{"status": "Done"}},
		{"action": "delete"},
	} {
		body["issueKeys"] = []string{"ARC-1"}
		op := ada.bulk(body)
		eq(t, str(op, "status"), "done", str(body, "action")+": finished")
		eq(t, count(op, "succeeded"), 0, str(body, "action")+": nothing changed")
		sameStrings(t, skips(op), []string{"ARC-1 project_archived"}, str(body, "action")+": skipped, with the reason")
	}
	shelved := ada.issue("ARC-1")
	eq(t, str(shelved, "priority"), "medium", "priority as it was")
	eq(t, str(shelved, "status", "category"), "todo", "status as it was")

	// By query, archived projects aren't matched at all.
	op := ada.bulk(obj{"action": "edit", "jql": "priority = medium", "edit": obj{"priority": "low"}})
	eq(t, count(op, "total"), 1, "only the active project's issue")
	eq(t, str(ada.issue("LIVE-1"), "priority"), "low", "changed")
	eq(t, str(ada.issue("ARC-1"), "priority"), "medium", "untouched")
}

func TestBulkResumeAndCancel(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada")
	mel := e.login("mel@example.com", "Mel")
	ada.createProject("RES", "kanban")
	for n := 1; n <= 5; n++ {
		ada.createIssue("RES", "task", fmt.Sprintf("T%d", n), nil)
	}
	ctx := context.Background()

	// Each job execution does one issue and hands over; a crash between an issue and its
	// checkpoint replays that issue, which is already done.
	e.App.Bulk.Budget = -time.Second
	var op obj
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "transition", "jql": "project = RES", "transition": obj{"status": "Done"}}, 202, &op)
	id := str(op, "id")
	// A second change while one is running is refused.
	r := ada.do("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"RES-1"}, "edit": obj{"priority": "low"}})
	eq(t, r.Status, 409, "one bulk change at a time")
	eq(t, str(r.JSON(), "code"), "bulk_in_progress", "in progress code")
	// Someone else isn't held up.
	mel.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"RES-1"}, "edit": obj{"priority": "low"}}, 202, nil)

	var jobID int64
	var args []byte
	if err := e.Pool.QueryRow(ctx, `SELECT id, args FROM river_job WHERE kind = 'bulk_operation' AND args->>'operationId' = $1`, id).Scan(&jobID, &args); err != nil {
		t.Fatal(err)
	}
	if err := e.App.RunJob(ctx, "bulk_operation", args); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, jobID)
	ada.get("/api/v1/bulk-operations/"+id, &op)
	eq(t, count(op, "processed"), 1, "one issue per execution")
	e.exec(`UPDATE bulk_operations SET cursor = 0, succeeded = 0 WHERE id = $1`, id) // the checkpoint was lost
	// The first execution is out of date now: running it again does nothing.
	if err := e.App.RunJob(ctx, "bulk_operation", args); err != nil {
		t.Fatal(err)
	}
	ada.get("/api/v1/bulk-operations/"+id, &op)
	eq(t, count(op, "processed"), 0, "a stale execution stops")
	e.DrainJobs()
	ada.get("/api/v1/bulk-operations/"+id, &op)
	eq(t, str(op, "status"), "done", "finished across executions")
	eq(t, count(op, "succeeded"), 5, "every issue counted once")
	if op["finishedAt"] == nil {
		t.Fatal("finishedAt missing")
	}
	for n := 1; n <= 5; n++ {
		var hist []obj
		ada.get(fmt.Sprintf("/api/v1/issues/RES-%d/history", n), &hist)
		moves := 0
		for _, h := range hist {
			if str(h, "field") == "status" {
				moves++
			}
		}
		eq(t, moves, 1, fmt.Sprintf("RES-%d moved once", n))
	}

	// Stopping: the issues done so far stay done.
	e.App.Bulk.Budget = time.Minute
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "jql": "project = RES", "edit": obj{"priority": "highest"}}, 202, &op)
	id = str(op, "id")
	ada.must("POST", "/api/v1/bulk-operations/"+id+"/cancel", nil, 200, &op)
	eq(t, str(op, "status"), "running", "stopping after the issue in hand")
	e.DrainJobs()
	ada.get("/api/v1/bulk-operations/"+id, &op)
	eq(t, str(op, "status"), "cancelled", "cancelled")
	eq(t, count(op, "processed"), 0, "stopped before any issue")
	ada.must("POST", "/api/v1/bulk-operations/"+id+"/cancel", nil, 200, &op)
	eq(t, str(op, "status"), "cancelled", "cancelling a finished change changes nothing")

	// A change whose job stopped responding is started again, then failed if it keeps stopping.
	ada.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "jql": "project = RES", "edit": obj{"priority": "low"}}, 202, &op)
	id = str(op, "id")
	e.exec(`UPDATE river_job SET state = 'completed', finalized_at = now() WHERE kind = 'bulk_operation'`) // the worker died
	e.exec(`UPDATE bulk_operations SET heartbeat_at = now() - interval '5 minutes' WHERE id = $1`, id)
	if err := e.App.RunJob(ctx, "bulk_rescue", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	eq(t, e.JobsOfKind("bulk_operation") > 0, true, "a new execution is queued")
	var seq, rescues int
	if err := e.Pool.QueryRow(ctx, `SELECT seq, rescues FROM bulk_operations WHERE id = $1`, id).Scan(&seq, &rescues); err != nil {
		t.Fatal(err)
	}
	eq(t, seq, 1, "seq moves on")
	eq(t, rescues, 1, "rescue counted")
	e.exec(`UPDATE river_job SET state = 'completed', finalized_at = now() WHERE kind = 'bulk_operation'`)
	e.exec(`UPDATE bulk_operations SET heartbeat_at = now() - interval '5 minutes', rescues = 3 WHERE id = $1`, id)
	if err := e.App.RunJob(ctx, "bulk_rescue", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	ada.get("/api/v1/bulk-operations/"+id, &op)
	eq(t, str(op, "status"), "failed", "gave up")
	if !strings.Contains(str(op, "error"), "stopped responding") {
		t.Fatalf("error = %q", str(op, "error"))
	}

	// A person deactivated mid-change: the change fails rather than acting for them.
	mel2 := e.login("zed@example.com", "Zed")
	mel2.must("POST", "/api/v1/bulk-operations", obj{"action": "edit", "issueKeys": []string{"RES-2"}, "edit": obj{"priority": "low"}}, 202, &op)
	ada.must("PATCH", "/api/v1/admin/users/"+mel2.id(), obj{"active": false}, 200, nil)
	e.DrainJobs()
	var status string
	if err := e.Pool.QueryRow(ctx, `SELECT status FROM bulk_operations WHERE id = $1`, str(op, "id")).Scan(&status); err != nil {
		t.Fatal(err)
	}
	eq(t, status, "failed", "a deactivated person's change fails")
}

func TestExportCSV(t *testing.T) {
	e := newEnv(t, withEnv("WFM_EXPORT_MAX_ROWS", "3"))
	ada := e.login("ada@example.com", "Ada")
	mel := e.login("mel@example.com", "Mel")
	ada.createProject("EXP", "scrum")
	rel := str(ada.release("EXP", obj{"name": "1.0"}), "id")
	ada.createIssue("EXP", "story", "=1+1", obj{"labels": []string{"b", "a"}, "storyPoints": 3, "assigneeId": mel.id(), "releaseIds": []string{rel}})
	ada.createIssue("EXP", "subtask", "Line one\nline two, with \"quotes\"", obj{"parentKey": "EXP-1"})

	r := ada.do("GET", "/api/v1/search/export?jql="+url.QueryEscape("project = EXP ORDER BY key"), nil)
	eq(t, r.Status, 200, "export")
	eq(t, r.Header.Get("Content-Type"), "text/csv; charset=utf-8", "content type")
	if cd := r.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="issues-`) || !strings.HasSuffix(cd, `.csv"`) {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if !bytes.HasPrefix(r.Body, []byte("\xEF\xBB\xBF")) {
		t.Fatal("no byte order mark")
	}
	if !bytes.Contains(r.Body, []byte("\r\n")) {
		t.Fatal("rows should end with CRLF")
	}
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(r.Body, []byte("\xEF\xBB\xBF")))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	eq(t, len(rows), 3, "header and two issues")
	head := rows[0]
	col := func(row []string, name string) string {
		t.Helper()
		n := slices.Index(head, name)
		if n < 0 {
			t.Fatalf("no column %q in %v", name, head)
		}
		return row[n]
	}
	eq(t, head[0], "Key", "first column")
	eq(t, col(rows[1], "Key"), "EXP-1", "key")
	eq(t, col(rows[1], "Summary"), "'=1+1", "formula guarded")
	eq(t, col(rows[1], "Labels"), "b; a", "labels, in the issue's order")
	eq(t, col(rows[1], "Assignee"), "Mel", "assignee")
	eq(t, col(rows[1], "Fix versions"), "1.0", "fix versions")
	eq(t, col(rows[1], "Story points"), "3", "points")
	eq(t, col(rows[1], "Status category"), "To Do", "category")
	eq(t, col(rows[1], "Priority"), "Medium", "priority")
	if _, err := time.Parse(time.RFC3339, col(rows[1], "Created")); err != nil || !strings.HasSuffix(col(rows[1], "Created"), "Z") {
		t.Fatalf("created %q is not RFC 3339 UTC", col(rows[1], "Created"))
	}
	eq(t, col(rows[2], "Parent"), "EXP-1", "parent")
	eq(t, col(rows[2], "Summary"), "Line one\nline two, with \"quotes\"", "quoted summary")

	// Too many is refused before anything is sent; a bad query is a 400.
	ada.createIssue("EXP", "story", "Three", nil)
	ada.createIssue("EXP", "story", "Four", nil)
	r = ada.do("GET", "/api/v1/search/export?jql="+url.QueryEscape("project = EXP"), nil)
	eq(t, r.Status, 422, "over the cap")
	eq(t, str(r.JSON(), "code"), "too_many", "too many code")
	ada.must("GET", "/api/v1/search/export?jql="+url.QueryEscape("status =="), nil, 400, nil)

	// A read-only token can export; signed-out callers and customers can't.
	var pat obj
	mel.must("POST", "/api/v1/me/tokens", obj{"name": "sheets", "scopes": []string{"read"}, "expiresInDays": 7}, 201, &pat)
	r = e.withToken(str(pat, "token")).do("GET", "/api/v1/search/export?jql="+url.QueryEscape("key = EXP-1"), nil)
	eq(t, r.Status, 200, "token export")
	e.anon().must("GET", "/api/v1/search/export", nil, 401, nil)
	ada.createProject("HELP", "service")
	carol := ada.addCustomer("HELP", "carol@example.com", "Carol")
	carol.must("GET", "/api/v1/search/export", nil, 403, nil)

	// An archived project's issues are exported only when asked for, as GET /search lists them.
	ada.createProject("OLD", "kanban")
	ada.createIssue("OLD", "task", "Shelved", nil)
	ada.must("POST", "/api/v1/projects/OLD/archive", nil, 200, nil)
	exported := func(query string) int {
		t.Helper()
		r := ada.do("GET", "/api/v1/search/export?jql="+url.QueryEscape("project = OLD")+query, nil)
		eq(t, r.Status, 200, "export"+query)
		rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(r.Body, []byte("\xEF\xBB\xBF")))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return len(rows) - 1
	}
	eq(t, exported(""), 0, "archived projects left out")
	eq(t, exported("&includeArchived=true"), 1, "archived projects included when asked")
}
