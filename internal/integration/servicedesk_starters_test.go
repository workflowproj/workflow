package integration

import (
	"slices"
	"strings"
	"testing"
)

// TestServiceDeskStarters creates a desk from each starter: its issue types, request types,
// queue and wording, and the rules that depend on the waiting status.
func TestServiceDeskStarters(t *testing.T) {
	e := newEnv(t)
	admin := e.login("ada@example.com", "Ada Admin")

	// The template lists its starters, the default first.
	var tpls []obj
	admin.get("/api/v1/project-templates", &tpls)
	var starters []string
	for _, tpl := range tpls {
		list, _ := tpl["starters"].([]any)
		if str(tpl, "id") != "service" {
			eq(t, len(list), 0, str(tpl, "id")+" has no starters")
			continue
		}
		for _, s := range list {
			starters = append(starters, str(s.(map[string]any), "id"))
		}
	}
	eq(t, strings.Join(starters, ","), "it,hr,general", "starters")

	admin.must("POST", "/api/v1/projects", obj{"key": "SCR", "name": "Scrum", "template": "scrum", "deskStarter": "hr"}, 400, nil)
	admin.must("POST", "/api/v1/projects", obj{"key": "BAD", "name": "Bad", "template": "service", "deskStarter": "legal"}, 400, nil)

	cases := []struct {
		key, starter, term, waiting, requestType string
		issueTypes                               []string
	}{
		{"ITD", "", "customer", "Waiting for customer", "Get IT help", []string{"Service request", "Incident", "Change"}},
		{"HRD", "hr", "employee", "Waiting for requester", "Raise a concern", []string{"HR request", "Case"}},
		{"GEN", "general", "requester", "Waiting for requester", "Ask a question", []string{"Request", "Problem"}},
	}
	for _, c := range cases {
		body := obj{"key": c.key, "name": c.key + " desk", "template": "service"}
		if c.starter != "" {
			body["deskStarter"] = c.starter
		}
		var p obj
		admin.must("POST", "/api/v1/projects", body, 201, &p)
		eq(t, str(p, "template"), "service", c.key+" is a service project")

		var desk obj
		admin.get("/api/v1/projects/"+c.key+"/service-desk", &desk)
		eq(t, str(desk, "requesterTerm"), c.term, c.key+" wording")

		var types []obj
		admin.get("/api/v1/projects/"+c.key+"/issue-types", &types)
		var names []string
		for _, it := range types {
			names = append(names, str(it, "name"))
		}
		eq(t, strings.Join(names, ","), strings.Join(c.issueTypes, ","), c.key+" issue types")

		rt := admin.requestType(c.key, c.requestType)
		var queues []obj
		admin.get("/api/v1/projects/"+c.key+"/queues", &queues)
		var qnames []string
		for _, q := range queues {
			qnames = append(qnames, str(q, "name"))
		}
		if !slices.Contains(qnames, c.waiting) {
			t.Fatalf("%s queues %v lack %q", c.key, qnames, c.waiting)
		}
		var cfg obj
		admin.get("/api/v1/projects/"+c.key+"/slas", &cfg)
		pause := toStrings(cfg["metrics"].([]any)[0].(map[string]any)["pauseStatuses"])
		slices.Sort(pause)
		eq(t, strings.Join(pause, ","), "Pending approval,"+c.waiting, c.key+" SLA pause statuses")

		// A reply from the person who raised it hands a waiting request back to support, and
		// the email says a reply is needed, whatever the waiting status is called.
		addr := strings.ToLower(c.key) + "@people.test"
		person := admin.addCustomer(c.key, addr, "Pat "+c.key)
		key := str(person.raise(c.key, str(rt, "id"), obj{"summary": "Hello", "description": "Something"}), "key")
		var trs []obj
		admin.get("/api/v1/issues/"+key+"/transitions", &trs)
		wait := ""
		for _, tr := range trs {
			if str(tr, "to", "name") == c.waiting {
				wait = str(tr, "id")
			}
		}
		if wait == "" {
			t.Fatalf("%s: no transition to %q in %v", c.key, c.waiting, trs)
		}
		admin.transitionTo(key, wait, nil)
		eq(t, statusName(admin.issue(key)), c.waiting, c.key+" waiting")
		if !strings.Contains(e.mailText(addr), key+" needs your reply") {
			t.Fatalf("%s: no needs-your-reply email:\n%s", c.key, e.mailText(addr))
		}
		person.must("POST", "/api/v1/portal/requests/"+key+"/comments", obj{"body": "Here you go"}, 201, nil)
		eq(t, statusName(admin.issue(key)), "Waiting for support", c.key+" handed back")
	}

	// The wording is a setting of the desk.
	var desk obj
	admin.must("PATCH", "/api/v1/projects/HRD/service-desk", obj{"requesterTerm": "colleague"}, 200, &desk)
	eq(t, str(desk, "requesterTerm"), "colleague", "changed wording")
	admin.must("PATCH", "/api/v1/projects/HRD/service-desk", obj{"requesterTerm": "minion"}, 400, nil)

	// The new icons are accepted on request types.
	var types []obj
	admin.get("/api/v1/projects/HRD/issue-types", &types)
	admin.must("POST", "/api/v1/projects/HRD/request-types", obj{"name": "Payroll query", "icon": "money", "issueTypeKey": str(types[0], "key")}, 201, nil)
}
