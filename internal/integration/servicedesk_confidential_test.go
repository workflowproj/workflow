package integration

import (
	"bufio"
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestConfidentialRequestTypes covers a confidential request type end to end: who reads its
// requests, every place a request could otherwise show, what a confidential request may not
// be tied to, and how the type's agents are kept.
func TestConfidentialRequestTypes(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada Admin") // organisation admin, creates the desk
	aaron := e.login("aaron@example.com", "Aaron Agent")
	hana := e.login("hana@example.com", "Hana HR")
	olga := e.login("olga@example.com", "Olga Outside")
	ada.must("POST", "/api/v1/projects", obj{"key": "HRC", "name": "People team", "template": "service", "deskStarter": "hr"}, 201, nil)
	for _, c := range []*Client{aaron, hana} {
		ada.must("POST", "/api/v1/projects/HRC/members", obj{"userId": c.id(), "roleKey": "admin"}, 201, nil)
	}
	eve := ada.addCustomer("HRC", "eve@example.com", "Eve Employee")

	// The HR starter's "Raise a concern" is confidential from the start, with the desk's
	// creator as its only agent.
	concern := ada.requestType("HRC", "Raise a concern")
	eq(t, concern["confidential"], any(true), "the concern type is confidential")
	agents := concern["agents"].([]any)
	eq(t, len(agents), 1, "one agent")
	eq(t, str(agents[0].(map[string]any), "id"), ada.id(), "the creator is the agent")
	question := ada.requestType("HRC", "Ask HR a question")
	eq(t, question["confidential"], any(false), "other types are open")

	put := func(c *Client, rt obj, extra obj, want int) Response {
		t.Helper()
		body := obj{"name": str(rt, "name"), "issueTypeKey": str(rt, "issueType", "key"), "icon": str(rt, "icon"), "group": str(rt, "group"), "description": str(rt, "description"), "fields": rt["fields"]}
		for k, v := range extra {
			body[k] = v
		}
		return c.must("PUT", "/api/v1/request-types/"+str(rt, "id"), body, want, nil)
	}

	// Everything that listens: a webhook for every event, and Aaron's live updates.
	rcv := newReceiver(t)
	ada.must("POST", "/api/v1/webhooks", obj{"projectKey": "HRC", "name": "all", "url": rcv.URL, "events": []string{"*"}}, 201, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.Srv.URL+"/api/v1/events?project=HRC", nil)
	res, err := aaron.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := make(chan string, 200)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	nextData := func() string {
		t.Helper()
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					t.Fatal("stream closed")
				}
				if strings.HasPrefix(l, "data: ") {
					return l
				}
			case <-ctx.Done():
				t.Fatal("timed out waiting for a live update")
			}
		}
	}
	for l := range lines {
		if strings.HasPrefix(l, "event: ready") {
			break
		}
	}
	<-lines // the ready event's data

	// Eve raises a concern, then an ordinary question.
	const secret = "My manager shouts at me"
	raised := eve.raise("HRC", str(concern, "id"), obj{"summary": secret, "description": "It happens every Monday. " + mentionOf(aaron)})
	key := str(raised, "key")
	open := str(eve.raise("HRC", str(question, "id"), obj{"summary": "How many days of leave do I have?"}), "key")
	e.DrainJobs()

	// Aaron's live updates start with the question: the concern never reached him.
	if d := nextData(); !strings.Contains(d, open) || strings.Contains(d, key+`"`) {
		t.Fatalf("first live update = %s", d)
	}
	// The webhook heard about the question only.
	rcv.mu.Lock()
	for _, d := range rcv.got {
		if strings.Contains(string(d.Body), secret) || strings.Contains(string(d.Body), `"`+key+`"`) {
			t.Errorf("webhook %s carries the confidential request: %s", d.Event, d.Body)
		}
	}
	heard := len(rcv.got)
	rcv.mu.Unlock()
	if heard == 0 {
		t.Fatal("the webhook heard nothing at all")
	}

	// To a project admin who is not an agent of the type, the request does not exist.
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/issues/" + key}, {"GET", "/api/v1/issues/" + key + "/request"}, {"GET", "/api/v1/issues/" + key + "/comments"},
		{"GET", "/api/v1/issues/" + key + "/history"}, {"GET", "/api/v1/issues/" + key + "/watchers"}, {"GET", "/api/v1/issues/" + key + "/worklogs"},
	} {
		aaron.must(c.method, c.path, nil, 404, nil)
	}
	aaron.must("PATCH", "/api/v1/issues/"+key, obj{"summary": "x"}, 404, nil)
	aaron.must("POST", "/api/v1/issues/"+key+"/comments", obj{"body": "x"}, 404, nil)
	aaron.must("DELETE", "/api/v1/issues/"+key, nil, 404, nil)
	sameStrings(t, aaron.search("project = HRC"), []string{open}, "Aaron's search")
	sameStrings(t, aaron.search(`summary ~ "manager"`), nil, "Aaron's text search")
	var queues []obj
	aaron.get("/api/v1/projects/HRC/queues", &queues)
	for _, q := range queues {
		var qi struct {
			Items []obj `json:"items"`
		}
		aaron.get("/api/v1/queues/"+str(q, "id")+"/issues", &qi)
		for _, it := range qi.Items {
			if strings.Contains(str(it, "issue", "key")+str(it, "key"), key) {
				t.Errorf("queue %s shows %s to Aaron", str(q, "name"), key)
			}
		}
	}
	eq(t, e.mentionsOf(aaron.id()), 0, "a mention in a confidential request tells no outsider")
	var notes struct {
		Items []obj `json:"items"`
	}
	aaron.get("/api/v1/notifications", &notes)
	for _, n := range notes.Items {
		if str(n, "issueKey") == key {
			t.Errorf("Aaron was notified about %s: %v", key, n)
		}
	}
	// An assistant acting for Aaron sees no more than he does.
	cs := e.mcpSession(t, aaron.newToken("mcp"))
	if out, isErr := call(t, cs, "get_issue", map[string]any{"key": key}); !isErr {
		t.Errorf("MCP get_issue answered: %s", out)
	}
	mustCall(t, cs, "get_issue", map[string]any{"key": open})
	if out := mustCall(t, cs, "search_issues", map[string]any{"jql": "project = HRC"}); strings.Contains(out, key+" ") || strings.Contains(out, secret) {
		t.Errorf("MCP search shows the request: %s", out)
	}

	// Its agent works it as usual and sees it marked.
	sameStrings(t, ada.search("project = HRC ORDER BY key ASC"), []string{key, open}, "Ada's search")
	eq(t, str(ada.issue(key), "summary"), secret, "the agent reads it")
	eq(t, ada.serviceRequest(key)["confidential"], any(true), "marked confidential")
	eq(t, ada.serviceRequest(open)["confidential"], any(false), "the question is not")
	// The person who raised it follows it in the help centre.
	var mine obj
	eve.get("/api/v1/portal/requests/"+key, &mine)
	eq(t, str(mine, "summary"), secret, "the requester reads their request")
	olga.must("GET", "/api/v1/issues/"+key, nil, 404, nil)

	// Time logged on it stays out of other people's timesheets.
	ada.must("POST", "/api/v1/issues/"+key+"/worklogs", obj{"timeSpentSeconds": 3600}, 201, nil)
	day := time.Now().UTC().Format(time.DateOnly)
	if body := string(aaron.get("/api/v1/worklogs?from="+day+"&to="+day+"&projects=HRC", nil).Body); strings.Contains(body, secret) || strings.Contains(body, `"`+key+`"`) {
		t.Errorf("Aaron's timesheet shows the request: %s", body)
	}
	if body := string(ada.get("/api/v1/worklogs?from="+day+"&to="+day+"&projects=HRC", nil).Body); !strings.Contains(body, key) {
		t.Errorf("Ada's timesheet lacks the request: %s", body)
	}

	// A confidential request stands alone and is worked by the type's agents.
	conflict := func(r Response, what string) {
		t.Helper()
		eq(t, str(r.JSON(), "code"), "confidential_request", what)
	}
	conflict(ada.must("POST", "/api/v1/issues/"+key+"/links", obj{"type": "relates", "targetKey": open}, 409, nil), "link from")
	conflict(ada.must("POST", "/api/v1/issues/"+open+"/links", obj{"type": "relates", "targetKey": key}, 409, nil), "link to")
	rel := ada.release("HRC", obj{"name": "1.0"})
	conflict(ada.must("PATCH", "/api/v1/issues/"+key, obj{"releaseIds": []string{str(rel, "id")}}, 409, nil), "release")
	ada.must("PATCH", "/api/v1/issues/"+key, obj{"assigneeId": aaron.id()}, 400, nil)
	ada.must("POST", "/api/v1/issues/"+key+"/watchers", obj{"userId": aaron.id()}, 400, nil)
	ada.must("PATCH", "/api/v1/issues/"+key, obj{"assigneeId": ada.id()}, 200, nil)

	// Only an agent of the type gives it to another request; a request tied to other issues
	// cannot take it.
	aaron.must("PATCH", "/api/v1/issues/"+open+"/request", obj{"requestTypeId": str(concern, "id")}, 403, nil)
	other := str(ada.createIssue("HRC", "hr_request", "Order new chairs", nil), "key")
	ada.must("POST", "/api/v1/issues/"+open+"/links", obj{"type": "relates", "targetKey": other}, 201, nil)
	conflict(ada.must("PATCH", "/api/v1/issues/"+open+"/request", obj{"requestTypeId": str(concern, "id")}, 409, nil), "an entangled request")
	conflict(put(ada, question, obj{"confidential": true, "agentIds": []string{ada.id()}}, 409), "an entangled type")

	// A project admin who is not an agent cannot let himself in or open the type up, though
	// he may still edit the rest of it.
	put(aaron, concern, obj{"agentIds": []string{ada.id(), aaron.id()}}, 403)
	put(aaron, concern, obj{"confidential": false}, 403)
	put(aaron, concern, obj{"description": "Tell HR, in confidence.", "confidential": true, "agentIds": []string{ada.id()}}, 200)
	aaron.must("GET", "/api/v1/issues/"+key, nil, 404, nil)

	// The agents: at least one, people who work in the project; changes are audited.
	put(ada, concern, obj{"agentIds": []string{}}, 400)
	put(ada, concern, obj{"agentIds": []string{eve.id()}}, 400)
	hana.must("GET", "/api/v1/issues/"+key, nil, 404, nil)
	put(ada, concern, obj{"agentIds": []string{ada.id(), hana.id()}}, 200)
	eq(t, str(hana.issue(key), "summary"), secret, "a new agent reads it")
	ada.must("PATCH", "/api/v1/issues/"+key, obj{"assigneeId": hana.id()}, 200, nil)
	ada.must("POST", "/api/v1/issues/"+key+"/comments", obj{"body": "Can you take this? " + mentionOf(hana) + " " + mentionOf(aaron)}, 201, nil)
	eq(t, e.mentionsOf(hana.id()), 1, "an agent is told about a mention")
	eq(t, e.mentionsOf(aaron.id()), 0, "an outsider still is not")

	// Taken off the type, Hana loses the request, what she was told about it and its assignment.
	put(hana, concern, obj{"agentIds": []string{ada.id()}}, 200) // an agent may step down
	hana.must("GET", "/api/v1/issues/"+key, nil, 404, nil)
	hana.get("/api/v1/notifications", &notes)
	for _, n := range notes.Items {
		if str(n, "issueKey") == key {
			t.Errorf("Hana still holds a notification about %s: %v", key, n)
		}
	}
	if a, _ := ada.issue(key)["assignee"].(map[string]any); a != nil {
		t.Errorf("still assigned to %v", a)
	}
	if n := ada.auditActions()["request_type.confidential"]; n < 3 {
		t.Errorf("request_type.confidential audited %d times, want at least 3", n)
	}

	// Deleting it tells nobody what it was.
	e.DrainJobs()
	rcv.mu.Lock()
	before := len(rcv.got)
	rcv.mu.Unlock()
	ada.must("POST", "/api/v1/issues/"+key+"/comments", obj{"body": "Closing this."}, 201, nil)
	e.DrainJobs()
	rcv.mu.Lock()
	eq(t, len(rcv.got), before, "no webhook for a confidential comment")
	rcv.mu.Unlock()

	// Opened up again, the request is an ordinary one.
	put(ada, concern, obj{"confidential": false}, 200)
	eq(t, str(aaron.issue(key), "summary"), secret, "no longer confidential")
	if !slices.Contains(aaron.search("project = HRC"), key) {
		t.Error("Aaron's search lacks the opened request")
	}
	ada.must("POST", "/api/v1/issues/"+key+"/links", obj{"type": "relates", "targetKey": open}, 201, nil)
}
