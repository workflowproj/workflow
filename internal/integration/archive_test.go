package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/workflowproj/workflow/internal/api"
)

// archiveRow is one write against an archived project and the refusal it must get.
type archiveRow struct {
	op     string // the OpenAPI operationId it exercises
	method string
	path   string
	body   any
	code   string // the problem code: project_archived unless set
	status int    // 409 unless set
}

// archiveExempt are the mutating operations that don't change a project, so archiving has no
// bearing on them (organisation settings, people, your own account, cross-project views), or
// whose archived behaviour has its own test below.
var archiveExempt = map[string]string{
	// Signing in and your own account.
	"devLogin": "auth", "localLogin": "auth", "localLoginTotp": "auth", "localLoginNewPassword": "auth",
	"localLoginTotpSetup": "auth", "localLoginTotpConfirm": "auth", "localForgotPassword": "auth",
	"localLinkInfo": "auth", "localRedeemLink": "auth", "localCheckPassword": "auth", "logout": "auth",
	"createMyToken": "me", "revokeMyToken": "me", "changeMyPassword": "me", "setupMyTotp": "me",
	"confirmMyTotp": "me", "disableMyTotp": "me", "regenerateMyRecoveryCodes": "me",
	"markNotificationsRead": "me", "updateMyEmailNotifications": "me", "updateMySlackNotifications": "me", "decideOAuthConsent": "me",
	"revokeMyConnectedApp": "me",
	// Organisation administration.
	"adminUpdateBranding": "admin", "adminUploadBrandLogo": "admin", "adminDeleteBrandLogo": "admin",
	"adminSendTestEmail": "admin", "adminDisconnectSlackWorkspace": "admin", "adminCreateUser": "admin", "adminUpdateUser": "admin",
	"adminInviteUser": "admin", "adminRevokeInvitation": "admin", "adminSetTemporaryPassword": "admin",
	"adminSendPasswordReset": "admin", "adminUnlockUser": "admin", "adminResetTotp": "admin",
	"adminRemovePassword": "admin", "adminCreateUserToken": "admin", "adminRevokeToken": "admin",
	"adminCreateGroup": "admin", "adminUpdateGroup": "admin", "adminDeleteGroup": "admin",
	"adminAddGroupMember": "admin", "adminRemoveGroupMember": "admin", "adminCreateRole": "admin",
	"adminUpdateRole": "admin", "adminDeleteRole": "admin", "adminCreateScimConnection": "admin",
	"adminRevokeScimConnection": "admin", "adminRotateScimConnection": "admin",
	"adminRunDirectorySync": "admin", "adminCreateScmConnection": "admin",
	"adminUpdateScmConnection": "admin", "adminDeleteScmConnection": "admin",
	"adminSyncScmConnection": "admin", "adminReprocessWebhookEvent": "admin",
	"adminRevokeConnectedApp": "admin",
	// Jira imports are set up org-wide; running one into an archived project is refused (TestJiraImportCloud).
	"adminCreateJiraImport": "admin", "adminTestJiraConnection": "admin", "adminUpdateJiraImport": "admin",
	"adminDeleteJiraImport": "admin", "adminDeleteJiraImportCredentials": "admin",
	"adminScanJiraImport": "admin", "adminDryRunJiraImport": "admin", "adminRunJiraImport": "admin",
	"adminCancelJiraImport": "admin",
	// Organisation-wide configuration and the caller's own views.
	"createField": "org", "updateField": "org", "deleteField": "org", "createProject": "org",
	"validateWorkflow":   "changes nothing",
	"createTimelineView": "own view", "updateTimelineView": "own view (keeps archived projects, see TestArchive)",
	"deleteTimelineView": "own view", "createDashboard": "own view", "updateDashboard": "own view",
	"deleteDashboard": "own view", "createFilter": "own view", "updateFilter": "own view", "deleteFilter": "own view",
	// A bulk change belongs to the person who started it; each issue in an archived project is
	// skipped with project_archived (TestBulkArchived).
	"createBulkOperation": "per issue", "cancelBulkOperation": "own operation",
	// Reads the stored key (audited), changes nothing; allowed in an archived project (TestArchive).
	"revealLicenceKey": "read",
	// The archive lifecycle itself (TestArchive).
	"archiveProject": "lifecycle", "restoreProject": "lifecycle", "deleteProject": "lifecycle",
}

// TestArchiveCoversEveryWrite makes every new mutating endpoint decide how archived projects
// treat it: refused in TestArchive's table, or exempt with a reason above.
func TestArchiveCoversEveryWrite(t *testing.T) {
	spec, err := api.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	covered := map[string]bool{}
	for _, r := range archiveRows(archiveFixtures{}) {
		covered[r.op] = true
	}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions {
				continue
			}
			id := strings.ToLower(op.OperationID[:1]) + op.OperationID[1:] // the embedded spec capitalises them
			if !covered[id] && archiveExempt[id] == "" {
				t.Errorf("%s %s (%s): add it to TestArchive's refused writes or to archiveExempt", method, path, id)
			}
			if covered[id] && archiveExempt[id] != "" {
				t.Errorf("%s is both refused and exempt", id)
			}
		}
	}
}

// archiveFixtures are the ids the refused writes act on, made before the projects are archived.
type archiveFixtures struct {
	story, other, decision, newer, otherIssue, request                string
	board, sprint, release, comment, worklog, link, crossLink, attach string
	rule, channel, webhook, issueType, member, workflow, workflowYAML string
	requestType, queue, customer, bobID, catID                        string
	requestTypeBody, sla                                              obj
	licence, seat, licenceComment, licenceFile                        string
}

func archiveRows(f archiveFixtures) []archiveRow {
	rid := uuid.NewString()
	return []archiveRow{
		// The project and its configuration.
		{op: "updateProject", method: "PATCH", path: "/projects/ARC", body: obj{"name": "Renamed"}},
		{op: "uploadProjectLogo", method: "PUT", path: "/projects/ARC/logo", body: "multipart"},
		{op: "deleteProjectLogo", method: "DELETE", path: "/projects/ARC/logo"},
		{op: "addProjectMember", method: "POST", path: "/projects/ARC/members", body: obj{"userId": f.catID, "roleKey": "member"}},
		{op: "updateProjectMember", method: "PATCH", path: "/projects/ARC/members/" + f.member, body: obj{"roleKey": "viewer"}},
		{op: "removeProjectMember", method: "DELETE", path: "/projects/ARC/members/" + f.member},
		{op: "createIssueType", method: "POST", path: "/projects/ARC/issue-types", body: obj{"key": "chore", "name": "Chore", "level": 0, "workflowId": f.workflow}},
		{op: "updateIssueType", method: "PATCH", path: "/projects/ARC/issue-types/" + f.issueType, body: obj{"name": "Renamed"}},
		{op: "deleteIssueType", method: "DELETE", path: "/projects/ARC/issue-types/" + f.issueType},
		{op: "linkProjectRepository", method: "POST", path: "/projects/ARC/repositories", body: obj{"repositoryId": rid}},
		{op: "unlinkProjectRepository", method: "DELETE", path: "/projects/ARC/repositories/" + rid},
		{op: "createBoard", method: "POST", path: "/projects/ARC/boards", body: obj{"name": "Another", "type": "kanban"}},
		{op: "updateBoard", method: "PUT", path: "/boards/" + f.board, body: obj{"name": "Renamed", "type": "scrum"}},
		{op: "deleteBoard", method: "DELETE", path: "/boards/" + f.board},
		{op: "createSprint", method: "POST", path: "/projects/ARC/sprints", body: obj{}},
		{op: "updateSprint", method: "PATCH", path: "/sprints/" + f.sprint, body: obj{"name": "Renamed"}},
		{op: "startSprint", method: "POST", path: "/sprints/" + f.sprint + "/start", body: obj{}},
		{op: "completeSprint", method: "POST", path: "/sprints/" + f.sprint + "/complete", body: obj{}},
		{op: "deleteSprint", method: "DELETE", path: "/sprints/" + f.sprint},
		{op: "createRelease", method: "POST", path: "/projects/ARC/releases", body: obj{"name": "2.0"}},
		{op: "updateRelease", method: "PATCH", path: "/releases/" + f.release, body: obj{"name": "1.1"}},
		{op: "shipRelease", method: "POST", path: "/releases/" + f.release + "/release", body: obj{}},
		{op: "deleteRelease", method: "DELETE", path: "/releases/" + f.release},
		{op: "updateReleaseSettings", method: "PATCH", path: "/projects/ARC/release-settings", body: obj{"createFromTags": true}},
		{op: "createLicence", method: "POST", path: "/projects/ARC/licences", body: obj{"name": "Late"}},
		{op: "updateLicence", method: "PATCH", path: "/licences/" + f.licence, body: obj{"name": "Renamed"}},
		{op: "assignLicenceSeat", method: "POST", path: "/licences/" + f.licence + "/seats", body: obj{"name": "Late Holder"}},
		{op: "removeLicenceSeat", method: "DELETE", path: "/licences/" + f.licence + "/seats/" + f.seat},
		{op: "createLicenceComment", method: "POST", path: "/licences/" + f.licence + "/comments", body: obj{"body": "Late"}},
		{op: "updateLicenceComment", method: "PATCH", path: "/licences/" + f.licence + "/comments/" + f.licenceComment, body: obj{"body": "Changed"}},
		{op: "deleteLicenceComment", method: "DELETE", path: "/licences/" + f.licence + "/comments/" + f.licenceComment},
		{op: "uploadLicenceAttachment", method: "POST", path: "/licences/" + f.licence + "/attachments", body: "multipart"},
		{op: "deleteLicenceAttachment", method: "DELETE", path: "/licence-attachments/" + f.licenceFile},
		{op: "deleteLicence", method: "DELETE", path: "/licences/" + f.licence},
		{op: "createAutomationRule", method: "POST", path: "/projects/ARC/automation-rules", body: obj{"name": "x", "trigger": obj{"type": "issue.created"}, "actions": []obj{{"type": "add_label", "label": "x"}}}},
		{op: "updateAutomationRule", method: "PUT", path: "/automation-rules/" + f.rule, body: obj{"name": "y", "trigger": obj{"type": "issue.created"}, "actions": []obj{{"type": "add_label", "label": "y"}}}},
		{op: "deleteAutomationRule", method: "DELETE", path: "/automation-rules/" + f.rule},
		{op: "createChatChannel", method: "POST", path: "/projects/ARC/chat-channels", body: obj{"provider": "mattermost", "name": "~new", "webhookUrl": "http://127.0.0.1:1/hooks/abc", "events": []string{"*"}}},
		{op: "updateChatChannel", method: "PATCH", path: "/chat-channels/" + f.channel, body: obj{"name": "~renamed"}},
		{op: "testChatChannel", method: "POST", path: "/chat-channels/" + f.channel + "/test", body: obj{}},
		{op: "deleteChatChannel", method: "DELETE", path: "/chat-channels/" + f.channel},
		{op: "createWebhook", method: "POST", path: "/webhooks", body: obj{"projectKey": "ARC", "name": "new", "url": "http://127.0.0.1:1/hook", "events": []string{"*"}}},
		{op: "updateWebhook", method: "PUT", path: "/webhooks/" + f.webhook, body: obj{"name": "renamed", "url": "http://127.0.0.1:1/hook", "events": []string{"*"}}},
		{op: "testWebhook", method: "POST", path: "/webhooks/" + f.webhook + "/test", body: obj{}},
		{op: "deleteWebhook", method: "DELETE", path: "/webhooks/" + f.webhook},
		{op: "createWorkflow", method: "POST", path: "/workflows", body: obj{"projectKey": "ARC", "yaml": strings.Replace(f.workflowYAML, "Software development", "Another", 1)}},
		{op: "applyWorkflow", method: "PUT", path: "/workflows/apply", body: obj{"projectKey": "ARC", "yaml": f.workflowYAML}},
		{op: "publishWorkflowVersion", method: "POST", path: "/workflows/" + f.workflow + "/versions", body: obj{"yaml": f.workflowYAML}},
		{op: "deleteWorkflow", method: "DELETE", path: "/workflows/" + f.workflow},
		// The archived programme can't take or lose teams, and nobody can add an archived team.
		{op: "addProgrammeTeam", method: "POST", path: "/projects/PRG/programme/teams", body: obj{"projectKey": "OTH"}},
		{op: "removeProgrammeTeam", method: "DELETE", path: "/projects/PRG/programme/teams/TEAM"},
		{op: "addProgrammeTeam", method: "POST", path: "/projects/LIVE/programme/teams", body: obj{"projectKey": "ARC"}},

		// Issues.
		{op: "createIssue", method: "POST", path: "/issues", body: obj{"projectKey": "ARC", "typeKey": "story", "summary": "New"}},
		{op: "updateIssue", method: "PATCH", path: "/issues/" + f.story, body: obj{"summary": "Renamed"}},
		{op: "updateIssue", method: "PATCH", path: "/issues/" + f.story, body: obj{"assigneeId": f.bobID}}, // assignee-only changes need just browse otherwise
		{op: "transitionIssue", method: "POST", path: "/issues/" + f.story + "/transitions", body: obj{"transitionId": "start-work"}},
		{op: "moveIssue", method: "POST", path: "/issues/" + f.story + "/move", body: obj{"beforeKey": f.other}},
		{op: "deleteIssue", method: "DELETE", path: "/issues/" + f.other},
		{op: "addComment", method: "POST", path: "/issues/" + f.story + "/comments", body: obj{"body": "Late thought"}},
		{op: "updateComment", method: "PATCH", path: "/comments/" + f.comment, body: obj{"body": "Edited"}},
		{op: "deleteComment", method: "DELETE", path: "/comments/" + f.comment},
		{op: "addWorklog", method: "POST", path: "/issues/" + f.story + "/worklogs", body: obj{"timeSpentSeconds": 3600}},
		{op: "updateWorklog", method: "PATCH", path: "/worklogs/" + f.worklog, body: obj{"timeSpentSeconds": 120}},
		{op: "deleteWorklog", method: "DELETE", path: "/worklogs/" + f.worklog},
		{op: "createIssueLink", method: "POST", path: "/issues/" + f.story + "/links", body: obj{"type": "relates", "targetKey": f.other}},
		{op: "createIssueLink", method: "POST", path: "/issues/" + f.otherIssue + "/links", body: obj{"type": "relates", "targetKey": f.story}}, // from an active project
		{op: "deleteIssueLink", method: "DELETE", path: "/issue-links/" + f.link},
		{op: "deleteIssueLink", method: "DELETE", path: "/issue-links/" + f.crossLink}, // its other end is active
		{op: "supersedeDecision", method: "POST", path: "/issues/" + f.decision + "/supersede", body: obj{"supersededByKey": f.newer}},
		{op: "addWatcher", method: "POST", path: "/issues/" + f.story + "/watchers", body: obj{}},
		{op: "removeWatcher", method: "DELETE", path: "/issues/" + f.story + "/watchers/" + f.bobID},
		{op: "uploadAttachment", method: "POST", path: "/issues/" + f.story + "/attachments", body: "multipart"},
		{op: "deleteAttachment", method: "DELETE", path: "/attachments/" + f.attach},
		{op: "createIssueBranch", method: "POST", path: "/issues/" + f.story + "/branches", body: obj{"repositoryId": rid}},

		// The archived service desk, as its agents use it.
		{op: "updateServiceDesk", method: "PATCH", path: "/projects/DESK/service-desk", body: obj{"portalName": "Renamed"}},
		{op: "createRequestType", method: "POST", path: "/projects/DESK/request-types", body: f.requestTypeBody},
		{op: "updateRequestType", method: "PUT", path: "/request-types/" + f.requestType, body: f.requestTypeBody},
		{op: "deleteRequestType", method: "DELETE", path: "/request-types/" + f.requestType},
		{op: "addServiceCustomer", method: "POST", path: "/projects/DESK/customers", body: obj{"email": "new@customer.test"}},
		{op: "removeServiceCustomer", method: "DELETE", path: "/projects/DESK/customers/" + f.customer},
		{op: "createQueue", method: "POST", path: "/projects/DESK/queues", body: obj{"name": "Mine", "jql": "assignee = currentUser()"}},
		{op: "updateQueue", method: "PATCH", path: "/queues/" + f.queue, body: obj{"name": "Renamed"}},
		{op: "deleteQueue", method: "DELETE", path: "/queues/" + f.queue},
		{op: "updateSlaConfig", method: "PUT", path: "/projects/DESK/slas", body: f.sla},
		{op: "updateServiceRequest", method: "PATCH", path: "/issues/" + f.request + "/request", body: obj{"requestTypeId": f.requestType}},
		{op: "addRequestParticipant", method: "POST", path: "/issues/" + f.request + "/participants", body: obj{"email": "dee@customer.test"}},
		{op: "removeRequestParticipant", method: "DELETE", path: "/issues/" + f.request + "/participants/" + f.customer},
		{op: "decideApproval", method: "POST", path: "/issues/" + f.request + "/approvals/" + rid, body: obj{"decision": "approve"}},
		// …and as its customers do: they can still read their requests, but the help centre is closed.
		{op: "addPortalComment", method: "POST", path: "/portal/requests/" + f.request + "/comments", body: obj{"body": "Any news?"}, code: "desk_closed"},
		{op: "uploadPortalAttachment", method: "POST", path: "/portal/requests/" + f.request + "/attachments", body: "multipart", code: "desk_closed"},
		{op: "decidePortalApproval", method: "POST", path: "/portal/requests/" + f.request + "/approval", body: obj{"decision": "approve"}, code: "desk_closed"},
		{op: "createPortalRequest", method: "POST", path: "/portal/projects/DESK/requests", body: obj{"requestTypeId": f.requestType, "values": obj{"summary": "Help"}}, status: 404},
		{op: "portalSignup", method: "POST", path: "/portal/signup/DESK", body: obj{"email": "someone@customer.test", "displayName": "Someone"}, status: 404},
	}
}

func TestArchive(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada") // org admin
	bob := e.login("bob@example.com", "Bob")
	cat := e.login("cat@example.com", "Cat")
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	t.Cleanup(sink.Close)

	// ARC is the project to archive, with something of everything in it; OTH stays active.
	ada.createProject("ARC", "scrum")
	ada.createProject("OTH", "kanban")
	ada.createProject("TEAM", "kanban")
	ada.createProject("PRG", "programme")
	ada.createProject("LIVE", "programme")
	ada.must("POST", "/api/v1/projects/PRG/programme/teams", obj{"projectKey": "TEAM"}, 201, nil)
	var members []obj
	ada.must("POST", "/api/v1/projects/ARC/members", obj{"userId": bob.id(), "roleKey": "member"}, 201, nil)
	ada.get("/api/v1/projects/ARC/members", &members)
	f := archiveFixtures{bobID: bob.id(), catID: cat.id()}
	for _, m := range members {
		if str(m, "user", "id") == bob.id() {
			f.member = str(m, "id")
		}
	}
	f.story = str(ada.createIssue("ARC", "story", "Pay by card", nil), "key")
	f.other = str(ada.createIssue("ARC", "story", "Refunds", nil), "key")
	f.decision = str(ada.createIssue("ARC", "decision", "One provider", nil), "key")
	f.newer = str(ada.createIssue("ARC", "decision", "Two providers", nil), "key")
	f.otherIssue = str(ada.createIssue("OTH", "task", "Elsewhere", nil), "key")
	var boards, types, wfs []obj
	ada.get("/api/v1/projects/ARC/boards", &boards)
	f.board = str(boards[0], "id")
	var sprint, release, comment, worklog, rule, channel, hook obj
	ada.must("POST", "/api/v1/projects/ARC/sprints", obj{}, 201, &sprint)
	f.sprint = str(sprint, "id")
	ada.must("POST", "/api/v1/projects/ARC/releases", obj{"name": "1.0"}, 201, &release)
	f.release = str(release, "id")
	var licence obj
	ada.must("PATCH", "/api/v1/projects/ARC", obj{"licences": true}, 200, nil)
	ada.must("POST", "/api/v1/projects/ARC/licences", obj{"name": "Editor", "seatsPurchased": 5, "key": "ABCD-EFGH-IJKL"}, 201, &licence)
	f.licence = str(licence, "id")
	ada.must("POST", "/api/v1/licences/"+f.licence+"/seats", obj{"name": "Sam Holder"}, 201, &licence)
	f.seat = str(licence["seats"].([]any)[0].(obj), "id")
	var licenceComment obj
	ada.must("POST", "/api/v1/licences/"+f.licence+"/comments", obj{"body": "Renew for a year"}, 201, &licenceComment)
	f.licenceComment = str(licenceComment, "id")
	f.licenceFile = str(ada.upload("/api/v1/licences/"+f.licence+"/attachments", "contract.txt", "terms").JSON(), "id")
	ada.must("POST", "/api/v1/issues/"+f.story+"/comments", obj{"body": "First"}, 201, &comment)
	f.comment = str(comment, "id")
	ada.must("POST", "/api/v1/issues/"+f.story+"/worklogs", obj{"timeSpentSeconds": 600}, 201, &worklog)
	f.worklog = str(worklog, "id")
	ada.must("POST", "/api/v1/issues/"+f.story+"/links", obj{"type": "blocks", "targetKey": f.other}, 201, nil)
	ada.must("POST", "/api/v1/issues/"+f.otherIssue+"/links", obj{"type": "blocks", "targetKey": f.other}, 201, nil)
	for _, l := range ada.issue(f.other)["links"].([]any) {
		l := l.(map[string]any)
		if str(l, "issue", "key") == f.story {
			f.link = str(l, "id")
		} else {
			f.crossLink = str(l, "id")
		}
	}
	r := ada.upload("/api/v1/issues/"+f.story+"/attachments", "notes.txt", "hello")
	eq(t, r.Status, 201, "attach: "+string(r.Body))
	f.attach = str(r.JSON(), "id")
	ada.must("POST", "/api/v1/issues/"+f.story+"/watchers", obj{"userId": bob.id()}, 204, nil)
	ada.must("POST", "/api/v1/projects/ARC/automation-rules", obj{"name": "Label", "trigger": obj{"type": "issue.created"}, "actions": []obj{{"type": "add_label", "label": "x"}}}, 201, &rule)
	f.rule = str(rule, "id")
	ada.must("POST", "/api/v1/projects/ARC/chat-channels", obj{"provider": "mattermost", "name": "~arc", "webhookUrl": sink.URL + "/hooks/abc", "events": []string{"*"}}, 201, &channel)
	f.channel = str(channel, "id")
	ada.must("POST", "/api/v1/webhooks", obj{"projectKey": "ARC", "name": "CI", "url": sink.URL, "events": []string{"*"}}, 201, &hook)
	f.webhook = str(hook, "id")
	ada.get("/api/v1/projects/ARC/issue-types", &types)
	for _, ty := range types {
		if str(ty, "key") == "story" {
			f.issueType = str(ty, "id")
		}
	}
	ada.get("/api/v1/workflows?project=ARC", &wfs)
	for _, w := range wfs {
		if str(w, "projectKey") == "ARC" {
			f.workflow = str(w, "id")
		}
	}
	var wf obj
	ada.get("/api/v1/workflows/"+f.workflow, &wf)
	f.workflowYAML = str(wf, "version", "yaml")

	// DESK is a service desk with a request bob is copied on and a customer.
	ada.createProject("DESK", "service")
	var rts []obj
	ada.get("/api/v1/projects/DESK/request-types", &rts)
	rt := rts[0]
	f.requestType = str(rt, "id")
	fields := []obj{}
	for _, fl := range rt["fields"].([]any) {
		fl := fl.(map[string]any)
		fields = append(fields, obj{"field": fl["field"], "label": fl["label"], "required": fl["required"]})
	}
	f.requestTypeBody = obj{"name": "Copy", "description": "", "icon": str(rt, "icon"), "issueTypeKey": str(rt, "issueType", "key"), "group": str(rt, "group"), "fields": fields}
	f.request = str(ada.raise("DESK", f.requestType, obj{"summary": "Badge broken"}), "key")
	var customer obj
	ada.must("POST", "/api/v1/projects/DESK/customers", obj{"email": "cy@customer.test"}, 201, &customer)
	f.customer = str(customer, "customer", "user", "id")
	ada.must("POST", "/api/v1/projects/DESK/customers", obj{"email": "dee@customer.test"}, 201, nil)
	ada.must("POST", "/api/v1/issues/"+f.request+"/participants", obj{"email": "cy@customer.test"}, 200, nil)
	var queues []obj
	ada.get("/api/v1/projects/DESK/queues", &queues)
	f.queue = str(queues[0], "id")
	ada.get("/api/v1/projects/DESK/slas", &f.sla)

	// A saved timeline of ARC and OTH.
	var view obj
	bob.must("POST", "/api/v1/timeline-views", obj{"name": "Both", "projects": []string{"ARC", "OTH"}}, 201, &view)

	// Only project administrators archive.
	bob.must("POST", "/api/v1/projects/ARC/archive", nil, 403, nil)
	var archived obj
	for _, key := range []string{"ARC", "PRG", "DESK"} {
		ada.must("POST", "/api/v1/projects/"+key+"/archive", nil, 200, &archived)
	}
	ada.must("POST", "/api/v1/projects/ARC/archive", nil, 200, &archived) // again: nothing changes
	if archived["archivedAt"] == nil || str(archived, "archivedBy", "id") != ada.id() {
		t.Fatalf("archived project: %v", archived)
	}
	eq(t, archived["canRestore"], any(true), "ada can restore")
	eq(t, e.count(`SELECT count(*) FROM audit_events WHERE action = 'project.archive'`), 3, "audited once per project")

	// Everyone who could browse it still can, with nothing more than that.
	var asBob obj
	bob.get("/api/v1/projects/ARC", &asBob)
	sameStrings(t, toStrings(asBob["myPermissions"]), []string{"project.browse"}, "browse only")
	eq(t, asBob["canRestore"], any(false), "bob can't restore")
	eq(t, bob.issue(f.story)["project"].(map[string]any)["archived"], any(true), "the issue says so")
	bob.get("/api/v1/boards/"+f.board, nil)
	cat.must("GET", "/api/v1/projects/ARC", nil, 200, nil) // open project, as before

	// It leaves the project list and search, unless asked for.
	var list []obj
	bob.get("/api/v1/projects", &list)
	if slices.Contains(keys(list), "ARC") {
		t.Fatalf("archived project listed: %v", keys(list))
	}
	bob.get("/api/v1/projects?archived=true", &list)
	sameStrings(t, keys(list), []string{"ARC", "PRG"}, "the archived projects bob can browse")
	ada.get("/api/v1/projects?archived=true", &list)
	sameStrings(t, keys(list), []string{"ARC", "DESK", "PRG"}, "and ada's")
	eq(t, len(bob.search("project = ARC")), 0, "not in search")
	var res struct {
		Issues []obj `json:"issues"`
	}
	bob.get("/api/v1/search?jql="+url.QueryEscape("project = ARC ORDER BY key")+"&includeArchived=true", &res)
	eq(t, len(res.Issues), 4, "the project's own issue list")
	// An issue key in the query resolves in the archived project too, for members as for admins.
	bob.get("/api/v1/search?jql="+url.QueryEscape(`issue in linkedIssues("`+f.other+`") AND project = ARC`)+"&includeArchived=true", &res)
	if len(res.Issues) != 1 || str(res.Issues[0], "key") != f.story {
		t.Fatalf("a key in an archived project: %v", keys(res.Issues))
	}

	// Every write is refused, for org admins too, with a problem that says how to get it back.
	for _, row := range archiveRows(f) {
		want, code := row.status, row.code
		if want == 0 {
			want = http.StatusConflict
		}
		if code == "" && want == http.StatusConflict {
			code = "project_archived"
		}
		var r Response
		if row.body == "multipart" {
			r = ada.uploadWith(row.method, "/api/v1"+row.path, "late.txt", "late")
		} else {
			r = ada.do(row.method, "/api/v1"+row.path, row.body)
		}
		if r.Status != want || (code != "" && str(r.JSON(), "code") != code) {
			t.Errorf("%s %s %s: %d %s, want %d %s", row.op, row.method, row.path, r.Status, r.Body, want, code)
		}
	}
	if r := ada.do("PATCH", "/api/v1/issues/"+f.story, obj{"summary": "x"}); !strings.Contains(string(r.Body), "ARC is archived. Restore it to make changes.") {
		t.Errorf("refusal: %s", r.Body)
	}
	eq(t, str(bob.issue(f.story), "summary"), "Pay by card", "unchanged")
	// The licence register stays readable, key included, for those who managed it.
	var reg, key obj
	bob.get("/api/v1/projects/ARC/licences", &reg)
	eq(t, len(reg["items"].([]any)), 1, "licences of an archived project")
	eq(t, reg["items"].([]any)[0].(obj)["canManage"], any(false), "read-only")
	ada.must("POST", "/api/v1/licences/"+f.licence+"/key/reveal", nil, 200, &key)
	eq(t, str(key, "key"), "ABCD-EFGH-IJKL", "key of an archived project's licence")
	var kept obj
	bob.get("/api/v1/licences/"+f.licence+"/comments", &kept)
	eq(t, len(kept["items"].([]any)), 1, "comments of an archived project's licence")
	eq(t, kept["items"].([]any)[0].(obj)["canDelete"], any(false), "but not to change")
	eq(t, string(bob.get("/api/v1/licence-attachments/"+f.licenceFile, nil).Body), "terms", "its files")
	bob.get("/api/v1/licences/"+f.licence+"/history", &kept)
	if len(kept["items"].([]any)) == 0 {
		t.Error("history of an archived project's licence")
	}

	// Saving a timeline keeps the archived project, which shows again when restored.
	bob.must("PUT", "/api/v1/timeline-views/"+str(view, "id"), obj{"name": "Both, renamed", "projects": []string{"OTH"}}, 200, &view)
	bob.get("/api/v1/timeline-views/"+str(view, "id"), &view)
	sameStrings(t, viewKeys(view), []string{"OTH"}, "the archived project isn't shown")
	eq(t, view["archivedProjects"], any(1.0), "but is counted")

	// Restoring: project administrators only.
	bob.must("POST", "/api/v1/projects/ARC/restore", nil, 403, nil)
	var restored obj
	ada.must("POST", "/api/v1/projects/ARC/restore", nil, 200, &restored)
	eq(t, restored["archivedAt"], any(nil), "restored")
	eq(t, e.count(`SELECT count(*) FROM audit_events WHERE action = 'project.restore'`), 1, "audited")
	ada.must("PATCH", "/api/v1/issues/"+f.story, obj{"summary": "Pay by card or wallet"}, 200, nil)
	bob.get("/api/v1/projects", &list)
	if !slices.Contains(keys(list), "ARC") {
		t.Fatalf("restored project not listed: %v", keys(list))
	}
	bob.get("/api/v1/timeline-views/"+str(view, "id"), &view)
	sameStrings(t, viewKeys(view), []string{"OTH", "ARC"}, "back in the timeline, after the projects saved with it")

	// An archived project can be deleted outright.
	ada.must("DELETE", "/api/v1/projects/PRG", nil, 204, nil)
}

// TestArchiveBackground covers what runs without anyone asking: scheduled rules, SLA breach
// notifications and Jira imports leave archived projects alone, and nothing catches up on restore.
func TestArchiveBackground(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada")
	ctx := context.Background()

	// A scheduled rule that's due while its project is archived doesn't run, then or on restore.
	ada.createProject("SCH", "kanban")
	ada.createIssue("SCH", "task", "Triage me", obj{"labels": []string{"needs-triage"}})
	var sched obj
	ada.must("POST", "/api/v1/projects/SCH/automation-rules", obj{
		"name": "Flag stale", "trigger": obj{"type": "schedule", "cron": "0 9 * * 1", "jql": `labels = needs-triage`},
		"actions": []obj{{"type": "add_label", "label": "stale"}},
	}, 201, &sched)
	ada.must("POST", "/api/v1/projects/SCH/archive", nil, 200, nil)
	e.exec(`UPDATE automation_rules SET next_run_at = now() - interval '1 minute' WHERE id = $1`, str(sched, "id"))
	if err := e.App.RunJob(ctx, "automation_schedule", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	e.DrainJobs()
	ada.must("POST", "/api/v1/projects/SCH/restore", nil, 200, nil)
	if err := e.App.RunJob(ctx, "automation_schedule", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	e.DrainJobs()
	eq(t, strings.Join(toStrings(ada.issue("SCH-1")["labels"]), ","), "needs-triage", "the missed run isn't replayed")

	// A breach while the desk is archived notifies nobody, then or on restore.
	ada.createProject("HELP", "service")
	var rts []obj
	ada.get("/api/v1/projects/HELP/request-types", &rts)
	req := ada.raise("HELP", str(rts[0], "id"), obj{"summary": "Email is down"})
	key := str(req, "key")
	ada.must("PATCH", "/api/v1/issues/"+key, obj{"assigneeId": ada.id()}, 200, nil)
	e.exec(`UPDATE issues SET created_at = now() - interval '10 days' WHERE id = $1`, uuid.MustParse(str(ada.issue(key), "id")))
	ada.must("PATCH", "/api/v1/issues/"+key, obj{"labels": []string{"email"}}, 200, nil) // recomputes the clocks
	e.DrainJobs()
	ada.must("POST", "/api/v1/projects/HELP/archive", nil, 200, nil)
	slaNotes := func() int {
		if err := e.App.RunJob(ctx, "sla_check", []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		e.DrainJobs()
		return e.count(`SELECT count(*) FROM notifications WHERE kind = 'sla'`)
	}
	eq(t, slaNotes(), 0, "no breach notification while archived")
	ada.must("POST", "/api/v1/projects/HELP/restore", nil, 200, nil)
	eq(t, slaNotes(), 0, "and none on restore")
}

// An archived team stays in its programme: taking it out would unlink its epics.
func TestArchivedTeamStaysInItsProgramme(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada")
	ada.createProject("PRG", "programme")
	ada.createProject("TEAM", "kanban")
	ada.must("POST", "/api/v1/projects/PRG/programme/teams", obj{"projectKey": "TEAM"}, 201, nil)
	ada.must("POST", "/api/v1/projects/TEAM/archive", nil, 200, nil)
	r := ada.do("DELETE", "/api/v1/projects/PRG/programme/teams/TEAM", nil)
	eq(t, r.Status, http.StatusConflict, "remove an archived team: "+string(r.Body))
	eq(t, str(r.JSON(), "code"), "project_archived", "the problem code")
	eq(t, e.count(`SELECT count(*) FROM audit_events WHERE action = 'programme.team_remove'`), 0, "nothing removed")
	ada.must("POST", "/api/v1/projects/TEAM/restore", nil, 200, nil)
	ada.must("DELETE", "/api/v1/projects/PRG/programme/teams/TEAM", nil, 200, nil)
}
