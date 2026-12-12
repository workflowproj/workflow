package integration

import (
	"context"
	"strings"
	"testing"
	"time"
)

func items(o obj) []obj {
	var out []obj
	for _, i := range o["items"].([]any) {
		out = append(out, i.(obj))
	}
	return out
}

func TestLicences(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada") // organisation admin
	bob := e.login("bob@example.com", "Bob") // a member of open projects
	cat := e.login("cat@example.com", "Cat")
	ada.createProject("IT", "kanban")
	ada.createProject("DEV", "kanban")
	ada.must("POST", "/api/v1/projects", obj{"key": "SEC", "name": "Secret", "template": "kanban", "access": "private", "licences": true}, 201, nil)

	// Off by default: the section answers 404 until it is turned on.
	eq(t, ada.project("IT")["licences"], any(false), "off by default")
	eq(t, ada.project("SEC")["licences"], any(true), "on at creation")
	ada.must("GET", "/api/v1/projects/IT/licences", nil, 404, nil)
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "Editor"}, 404, nil)
	bob.must("PATCH", "/api/v1/projects/IT", obj{"licences": true}, 403, nil)
	ada.must("PATCH", "/api/v1/projects/IT", obj{"licences": true}, 200, nil)
	ada.must("PATCH", "/api/v1/projects/DEV", obj{"licences": true}, 200, nil)
	eq(t, e.count(`SELECT count(*) FROM audit_events WHERE action = 'project.licences'`), 3, "switch audited")

	// A licence for named people, priced per seat.
	var editor obj
	ada.must("POST", "/api/v1/projects/IT/licences", obj{
		"name": " Editor Pro ", "vendor": "Acme", "model": "named", "seatsPurchased": 3, "cost": 10, "currency": "gbp",
		"costBasis": "per_seat", "billingPeriod": "monthly", "ownerId": bob.id(), "renewalDate": "2030-06-30", "autoRenew": true, "noticeDays": 30,
		"reference": "PO-1", "contractUrl": "https://contracts.example.com/editor", "key": "AAAA-BBBB-CCCC-DDDD",
	}, 201, &editor)
	id := str(editor, "id")
	eq(t, str(editor, "name"), "Editor Pro", "trimmed")
	eq(t, str(editor, "currency"), "GBP", "upper-cased")
	eq(t, editor["yearlyCost"], any(360.0), "3 seats x 10 x 12")
	eq(t, editor["monthlyCost"], any(30.0), "monthly")
	eq(t, str(editor, "noticeBy"), "2030-05-31", "notice deadline")
	eq(t, str(editor, "owner", "id"), bob.id(), "owner")
	eq(t, editor["hasKey"], any(true), "has a key")
	eq(t, str(editor, "keyHint"), "…DDDD", "hint")
	if strings.Contains(string(ada.get("/api/v1/licences/"+id, nil).Body), "AAAA-BBBB") {
		t.Fatal("the key is in the licence")
	}
	var stored string
	if err := e.Pool.QueryRow(context.Background(), `SELECT key_enc FROM licences WHERE id = $1`, id).Scan(&stored); err != nil || stored == "" || strings.Contains(stored, "AAAA") {
		t.Fatalf("key at rest: %q %v", stored, err)
	}

	// Validation.
	for name, body := range map[string]obj{
		"no name":             {"name": " "},
		"bad currency":        {"name": "x", "currency": "pounds"},
		"negative cost":       {"name": "x", "cost": -1},
		"per seat, no seats":  {"name": "x", "costBasis": "per_seat"},
		"site with seats":     {"name": "x", "model": "site", "seatsPurchased": 5},
		"site per seat":       {"name": "x", "model": "site", "costBasis": "per_seat"},
		"in use > purchased":  {"name": "x", "model": "floating", "seatsPurchased": 5, "seatsInUse": 6},
		"ends before start":   {"name": "x", "startDate": "2030-02-01", "endDate": "2030-01-01"},
		"contract not a link": {"name": "x", "contractUrl": "javascript:alert(1)"},
		"unknown owner":       {"name": "x", "ownerId": "00000000-0000-4000-8000-000000000000"},
		"bad status":          {"name": "x", "status": "paused"},
	} {
		if r := ada.do("POST", "/api/v1/projects/IT/licences", body); r.Status != 400 && r.Status != 422 {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}

	// Anyone who can browse sees licences and costs; only licence.manage changes them or sees keys.
	var list obj
	bob.get("/api/v1/projects/IT/licences", &list)
	eq(t, len(items(list)), 1, "bob sees the register")
	eq(t, items(list)[0]["canManage"], any(false), "bob can't manage")
	bob.must("POST", "/api/v1/projects/IT/licences", obj{"name": "Mine"}, 403, nil)
	bob.must("PATCH", "/api/v1/licences/"+id, obj{"name": "Mine"}, 403, nil)
	bob.must("POST", "/api/v1/licences/"+id+"/seats", obj{"userId": bob.id()}, 403, nil)
	bob.must("POST", "/api/v1/licences/"+id+"/key/reveal", nil, 403, nil)
	bob.must("DELETE", "/api/v1/licences/"+id, nil, 403, nil)
	e.anon().must("GET", "/api/v1/projects/IT/licences", nil, 401, nil)
	// A custom role with licence.manage is enough: no need to be a project admin.
	ada.must("POST", "/api/v1/admin/roles", obj{"key": "assets", "name": "Asset manager", "permissions": []string{"project.browse", "licence.manage"}}, 201, nil)
	ada.must("POST", "/api/v1/projects/IT/members", obj{"userId": cat.id(), "roleKey": "assets"}, 201, nil)
	cat.must("PATCH", "/api/v1/licences/"+id, obj{"notes": "Renewed by Cat"}, 200, nil)
	cat.must("PATCH", "/api/v1/projects/IT", obj{"name": "x"}, 403, nil)

	// Seats: named people, with or without an account, never more than were purchased.
	var detail obj
	ada.must("POST", "/api/v1/licences/"+id+"/seats", obj{"userId": bob.id(), "note": "Design"}, 201, &detail)
	ada.must("POST", "/api/v1/licences/"+id+"/seats", obj{"userId": bob.id()}, 409, nil)
	ada.must("POST", "/api/v1/licences/"+id+"/seats", obj{}, 400, nil)
	ada.must("POST", "/api/v1/licences/"+id+"/seats", obj{"name": "Dana Contractor", "email": "dana@contractors.example"}, 201, nil)
	ada.must("POST", "/api/v1/licences/"+id+"/seats", obj{"userId": cat.id()}, 201, &detail)
	r := ada.must("POST", "/api/v1/licences/"+id+"/seats", obj{"name": "One Too Many"}, 409, nil)
	eq(t, str(r.JSON(), "code"), "no_seats_left", "full")
	seats := detail["seats"].([]any)
	eq(t, len(seats), 3, "seat holders")
	eq(t, detail["seatsUsed"], any(3.0), "used")
	eq(t, detail["unusedSeats"], any(0.0), "unused")
	// Fewer seats than holders is refused; so is changing the model while people hold seats.
	ada.must("PATCH", "/api/v1/licences/"+id, obj{"seatsPurchased": 2}, 400, nil)
	ada.must("PATCH", "/api/v1/licences/"+id, obj{"model": "floating"}, 400, nil)
	var danaSeat string
	for _, s := range seats {
		if str(s.(obj), "name") == "Dana Contractor" {
			danaSeat = str(s.(obj), "id")
		}
	}
	ada.must("DELETE", "/api/v1/licences/"+id+"/seats/"+danaSeat, nil, 204, nil)
	ada.must("DELETE", "/api/v1/licences/"+id+"/seats/"+danaSeat, nil, 404, nil)
	ada.must("PATCH", "/api/v1/licences/"+id, obj{"seatsPurchased": 4}, 200, &detail)
	eq(t, detail["unusedSeats"], any(2.0), "two free")
	eq(t, detail["yearlyCost"], any(480.0), "4 seats")
	eq(t, detail["unusedYearlyCost"], any(240.0), "half unused")
	eq(t, detail["hasKey"], any(true), "a change without key keeps the key")

	// The key: revealed to managers in the app, audited each time, never to tokens.
	var key obj
	ada.must("POST", "/api/v1/licences/"+id+"/key/reveal", nil, 200, &key)
	eq(t, str(key, "key"), "AAAA-BBBB-CCCC-DDDD", "revealed")
	eq(t, e.count(`SELECT count(*) FROM audit_events WHERE action = 'licence.key.reveal'`), 1, "reveal audited")
	var pat obj
	ada.must("POST", "/api/v1/me/tokens", obj{"name": "script", "scopes": []string{"read", "write"}, "expiresInDays": 30}, 201, &pat)
	tok := e.withToken(str(pat, "token"))
	tok.must("GET", "/api/v1/licences/"+id, nil, 200, nil)
	tok.must("POST", "/api/v1/licences/"+id+"/key/reveal", nil, 403, nil)
	ada.must("PATCH", "/api/v1/licences/"+id, obj{"key": ""}, 200, &detail)
	eq(t, detail["hasKey"], any(false), "key removed")
	ada.must("POST", "/api/v1/licences/"+id+"/key/reveal", nil, 404, nil)

	// Floating and site licences; seats are a figure, not people.
	var floating, site obj
	ada.must("POST", "/api/v1/projects/DEV/licences", obj{
		"name": "CAD", "vendor": "Acme", "model": "floating", "seatsPurchased": 20, "seatsInUse": 15, "cost": 5000, "currency": "EUR",
		"billingPeriod": "annual", "renewalDate": time.Now().UTC().AddDate(0, 0, 20).Format("2006-01-02"), "ownerId": bob.id(),
	}, 201, &floating)
	eq(t, floating["unusedYearlyCost"], any(1250.0), "a quarter unused")
	ada.must("POST", "/api/v1/licences/"+str(floating, "id")+"/seats", obj{"userId": bob.id()}, 409, nil)
	ada.must("POST", "/api/v1/projects/DEV/licences", obj{"name": "Antivirus", "model": "site", "cost": 1200, "currency": "GBP", "billingPeriod": "one_time"}, 201, &site)
	eq(t, site["oneTimeCost"], any(1200.0), "one-time")
	eq(t, site["yearlyCost"], any(0.0), "not recurring")
	ada.must("POST", "/api/v1/projects/DEV/licences", obj{"name": "Old tool", "status": "cancelled", "cost": 99999, "currency": "GBP"}, 201, nil)
	ada.must("POST", "/api/v1/projects/SEC/licences", obj{"name": "Vault", "cost": 100, "currency": "USD"}, 201, nil)

	// All projects: only those the caller can browse, totals per currency, cancelled not counted.
	var all obj
	ada.get("/api/v1/licences", &all)
	eq(t, len(items(all)), 5, "ada sees every project")
	bob.get("/api/v1/licences", &all)
	eq(t, len(items(all)), 4, "bob does not see the private project")
	eq(t, len(all["projects"].([]any)), 2, "bob's projects with the section on")
	sum := all["summary"].(obj)
	eq(t, sum["live"], any(3.0), "live")
	eq(t, sum["renewingSoon"], any(1.0), "renewing soon")
	totals := sum["totals"].([]any)
	eq(t, len(totals), 2, "two currencies")
	eq(t, str(totals[0].(obj), "currency"), "EUR", "largest first")
	eq(t, totals[0].(obj)["yearlyCost"], any(5000.0), "EUR a year")
	eq(t, totals[1].(obj)["yearlyCost"], any(480.0), "GBP a year")
	eq(t, totals[1].(obj)["oneTimeCost"], any(1200.0), "GBP one-time")
	for query, want := range map[string]int{
		"projects=DEV": 3, "status=cancelled": 1, "model=named": 2, "vendor=acme": 2, "holderId=" + cat.id(): 1, "renewingWithin=30": 1, "projects=SEC": 0,
	} {
		bob.get("/api/v1/licences?"+query, &all)
		eq(t, len(items(all)), want, query)
	}
	bob.must("GET", "/api/v1/licences?status=nope", nil, 400, nil)
	bob.must("GET", "/api/v1/licences/"+str(site, "id"), nil, 200, nil)
	var vault obj
	ada.get("/api/v1/projects/SEC/licences", &vault)
	bob.must("GET", "/api/v1/licences/"+str(items(vault)[0], "id"), nil, 404, nil)
	bob.must("GET", "/api/v1/projects/SEC/licences", nil, 404, nil)

	// CSV export: the same list, no keys.
	csv := bob.do("GET", "/api/v1/licences/export?projects=IT", nil)
	eq(t, csv.Status, 200, "export")
	body := string(csv.Body)
	if !strings.Contains(body, "Project,Name,Vendor") || !strings.Contains(body, "IT,Editor Pro,Acme,active,named,4,2,2,10.00,GBP,per_seat,monthly,480.00") || strings.Contains(body, "CAD") {
		t.Fatalf("csv: %s", body)
	}
	e.anon().must("GET", "/api/v1/licences/export", nil, 401, nil)

	// Turning the section off hides the licences and keeps them.
	ada.must("PATCH", "/api/v1/projects/DEV", obj{"licences": false}, 200, nil)
	bob.must("GET", "/api/v1/licences/"+str(site, "id"), nil, 404, nil)
	bob.get("/api/v1/licences", &all)
	eq(t, len(items(all)), 1, "only IT now")
	ada.must("PATCH", "/api/v1/projects/DEV", obj{"licences": true}, 200, nil)
	bob.get("/api/v1/licences", &all)
	eq(t, len(items(all)), 4, "back")

	// Deleting.
	ada.must("DELETE", "/api/v1/licences/"+id, nil, 204, nil)
	ada.must("GET", "/api/v1/licences/"+id, nil, 404, nil)
	eq(t, e.count(`SELECT count(*) FROM licence_seats`), 0, "seats go with the licence")
	for action, want := range map[string]int{"licence.create": 5, "licence.delete": 1, "licence.seat.assign": 3, "licence.seat.remove": 1} {
		eq(t, e.count(`SELECT count(*) FROM audit_events WHERE action = $1`, action), want, action)
	}
}

func TestLicenceReminders(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	ada := e.login("ada@example.com", "Ada")
	bob := e.login("bob@example.com", "Bob")
	ada.must("POST", "/api/v1/projects", obj{"key": "IT", "name": "IT", "template": "kanban", "licences": true}, 201, nil)
	now := time.Date(2030, 1, 1, 9, 0, 0, 0, time.UTC)
	e.App.Licences.Now = func() time.Time { return now }
	date := func(days int) string { return now.AddDate(0, 0, days).Format("2006-01-02") }
	run := func() {
		t.Helper()
		if err := e.App.RunJob(ctx, "licence_renewals", []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		e.DrainJobs()
	}
	var editor obj
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "Editor", "ownerId": bob.id(), "renewalDate": date(45), "cost": 100, "currency": "EUR"}, 201, &editor)
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "Far away", "ownerId": bob.id(), "renewalDate": date(200)}, 201, nil)
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "Cancelled", "ownerId": bob.id(), "renewalDate": date(10), "status": "cancelled"}, 201, nil)
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "No owner", "renewalDate": date(10)}, 201, nil)
	// Renews by itself: what matters is the last day to give notice.
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "CAD", "ownerId": bob.id(), "renewalDate": date(95), "autoRenew": true, "noticeDays": 90}, 201, nil)

	run()
	run() // again the same day: nothing twice
	var inbox obj
	bob.get("/api/v1/notifications", &inbox)
	eq(t, len(items(inbox)), 2, "two reminders")
	titles := map[string]obj{}
	for _, n := range items(inbox) {
		titles[str(n, "title")] = n
	}
	n, ok := titles["Editor renews in 45 days"]
	if !ok || titles["CAD: last day to give notice is in 5 days"] == nil {
		t.Fatalf("notifications: %v", inbox)
	}
	eq(t, str(n, "kind"), "licence_renewal", "kind")
	eq(t, str(n, "link"), "/projects/IT/licences?licence="+str(editor, "id"), "link")
	msgs := e.mailbox("bob@example.com")
	eq(t, len(msgs), 2, "emailed")
	var mail string
	for _, m := range msgs {
		if m.Subject == "Editor renews in 45 days" {
			mail = m.Text
		}
	}
	if !strings.Contains(mail, "It costs EUR 100.00 a year.") || !strings.Contains(mail, e.Cfg.PublicURL+"/projects/IT/licences?licence=") {
		t.Fatalf("email: %q", mail)
	}

	// The next thresholds: 30 days, then 7; once each.
	now = now.AddDate(0, 0, 15)
	run()
	now = now.AddDate(0, 0, 5)
	run()
	eq(t, len(e.mailbox("bob@example.com")), 3, "30-day reminder, once")
	now = now.AddDate(0, 0, 20)
	run()
	eq(t, len(e.mailbox("bob@example.com")), 4, "7-day reminder")
	// A new renewal date starts over.
	ada.must("PATCH", "/api/v1/licences/"+str(editor, "id"), obj{"renewalDate": now.AddDate(0, 0, 3).Format("2006-01-02")}, 200, nil)
	run()
	eq(t, len(e.mailbox("bob@example.com")), 5, "new date")

	// Paused email: the notification only. Archived projects and switched-off sections: nothing.
	bob.must("PATCH", "/api/v1/me/email-notifications", obj{"paused": true}, 200, nil)
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "Quiet", "ownerId": bob.id(), "renewalDate": now.AddDate(0, 0, 5).Format("2006-01-02")}, 201, nil)
	run()
	eq(t, len(e.mailbox("bob@example.com")), 5, "paused")
	eq(t, e.count(`SELECT count(*) FROM notifications WHERE kind = 'licence_renewal'`), 6, "still in the app")
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "Hidden", "ownerId": bob.id(), "renewalDate": now.AddDate(0, 0, 6).Format("2006-01-02")}, 201, nil)
	ada.must("POST", "/api/v1/projects/IT/archive", nil, 200, nil)
	run()
	eq(t, e.count(`SELECT count(*) FROM notifications WHERE kind = 'licence_renewal'`), 6, "archived")
}
