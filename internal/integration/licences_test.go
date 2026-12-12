package integration

import (
	"context"
	"encoding/json"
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
	eq(t, str(n, "kind"), "licences", "kind")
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
	eq(t, e.count(`SELECT count(*) FROM notifications WHERE kind = 'licences'`), 6, "still in the app")
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "Hidden", "ownerId": bob.id(), "renewalDate": now.AddDate(0, 0, 6).Format("2006-01-02")}, 201, nil)
	ada.must("POST", "/api/v1/projects/IT/archive", nil, 200, nil)
	run()
	eq(t, e.count(`SELECT count(*) FROM notifications WHERE kind = 'licences'`), 6, "archived")
}

func TestLicenceHistory(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada")
	bob := e.login("bob@example.com", "Bob")
	ada.must("POST", "/api/v1/projects", obj{"key": "IT", "name": "IT", "template": "kanban", "licences": true}, 201, nil)
	var l obj
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "Editor", "seatsPurchased": 5, "cost": 100, "key": "AAAA-BBBB-CCCC-DDDD"}, 201, &l)
	id := str(l, "id")
	ada.must("PATCH", "/api/v1/licences/"+id, obj{"name": "Editor"}, 200, nil) // nothing changes: no entry
	ada.must("PATCH", "/api/v1/licences/"+id, obj{
		"status": "trial", "cost": 120, "ownerId": bob.id(), "renewalDate": "2031-03-01", "notes": "Negotiated", "key": "ZZZZ-YYYY-XXXX-WWWW",
	}, 200, nil)
	ada.must("POST", "/api/v1/licences/"+id+"/seats", obj{"name": "Sam Holder"}, 201, nil)
	ada.must("POST", "/api/v1/licences/"+id+"/key/reveal", nil, 200, nil)

	var h obj
	ada.get("/api/v1/licences/"+id+"/history", &h)
	entries := items(h)
	eq(t, len(entries), 4, "created, updated, seat, reveal")
	eq(t, str(entries[0], "action"), "licence.key.reveal", "newest first")
	eq(t, str(entries[1], "action"), "licence.seat.assign", "seat")
	eq(t, str(entries[1], "detail"), "Sam Holder", "who got the seat")
	eq(t, str(entries[3], "action"), "licence.create", "oldest last")
	eq(t, str(entries[2], "actor", "displayName"), "Ada", "who")
	changes := map[string]obj{}
	for _, c := range entries[2]["changes"].([]any) {
		changes[str(c.(obj), "field")] = c.(obj)
	}
	eq(t, len(changes), 6, "six fields changed")
	eq(t, str(changes["status"], "from")+"→"+str(changes["status"], "to"), "active→trial", "status")
	eq(t, str(changes["cost"], "from")+"→"+str(changes["cost"], "to"), "100.00→120.00", "cost")
	eq(t, str(changes["owner"], "to"), "Bob", "the owner by name")
	eq(t, str(changes["renewalDate"], "to"), "2031-03-01", "date")
	eq(t, str(changes["notes"], "to"), "", "notes are not copied")
	eq(t, str(changes["key"], "to"), "set", "the key is only set or removed")
	raw := string(ada.get("/api/v1/licences/"+id+"/history", nil).Body)
	if strings.Contains(raw, "ZZZZ") || strings.Contains(raw, "AAAA") || strings.Contains(raw, "Negotiated") {
		t.Fatalf("history gives away a key or the notes: %s", raw)
	}
	var stored string
	if err := e.Pool.QueryRow(context.Background(), `SELECT string_agg(data::text, ' ') FROM audit_events WHERE target_type = 'licence'`).Scan(&stored); err != nil || strings.Contains(stored, "ZZZZ") {
		t.Fatalf("audit log: %q %v", stored, err)
	}

	// Anyone who sees the licence sees its history, without who looked at the key.
	bob.get("/api/v1/licences/"+id+"/history", &h)
	eq(t, len(items(h)), 3, "no reveal for Bob")
	for _, en := range items(h) {
		if str(en, "action") == "licence.key.reveal" {
			t.Fatal("Bob sees who revealed the key")
		}
	}
	// Entries written before changes were listed field by field still read.
	e.exec(`INSERT INTO audit_events (actor_type, action, target_type, target_id, data) VALUES ('user', 'licence.update', 'licence', $1, '{"name":"Editor","status":{"from":"trial","to":"active"},"key":"removed"}')`, id)
	ada.get("/api/v1/licences/"+id+"/history", &h)
	old := items(h)[0]["changes"].([]any)
	eq(t, len(old), 2, "old shape")
	eq(t, str(old[0].(obj), "field"), "status", "old status change")

	ada.must("POST", "/api/v1/projects", obj{"key": "SEC", "name": "Secret", "template": "kanban", "access": "private", "licences": true}, 201, nil)
	ada.must("POST", "/api/v1/projects/SEC/licences", obj{"name": "Hidden"}, 201, &l)
	bob.must("GET", "/api/v1/licences/"+str(l, "id")+"/history", nil, 404, nil)
}

func TestLicenceCommentsAndAttachments(t *testing.T) {
	e := newEnv(t, withEnv("WFM_ATTACHMENT_MAX_MB", "1"))
	ada := e.login("ada@example.com", "Ada")
	bob := e.login("bob@example.com", "Bob")
	cat := e.login("cat@example.com", "Cat")
	ada.must("POST", "/api/v1/projects", obj{"key": "IT", "name": "IT", "template": "kanban", "licences": true}, 201, nil)
	ada.must("POST", "/api/v1/projects", obj{"key": "SEC", "name": "Secret", "template": "kanban", "access": "private", "licences": true}, 201, nil)
	var l, hidden obj
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "Editor", "ownerId": ada.id()}, 201, &l)
	ada.must("POST", "/api/v1/projects/SEC/licences", obj{"name": "Hidden"}, 201, &hidden)
	id, base := str(l, "id"), "/api/v1/licences/"+str(l, "id")

	// Comments: anyone who may comment in the project; the owner is told.
	var c obj
	bob.must("POST", base+"/comments", obj{"body": "  "}, 400, nil)
	bob.must("POST", base+"/comments", obj{"body": "Do we still need **all** seats?"}, 201, &c)
	eq(t, str(c, "author", "displayName"), "Bob", "author")
	eq(t, c["canEdit"], any(true), "own comment")
	e.DrainJobs()
	var inbox obj
	ada.get("/api/v1/notifications", &inbox)
	eq(t, len(items(inbox)), 1, "the owner is told")
	eq(t, str(items(inbox)[0], "title"), "Bob commented on Editor", "title")
	eq(t, str(items(inbox)[0], "kind"), "licences", "kind")
	eq(t, str(items(inbox)[0], "link"), "/projects/IT/licences?licence="+id, "link")
	mails := e.mailbox("ada@example.com")
	eq(t, len(mails), 1, "and emailed")
	if m := mails[0]; m.Subject != "Bob commented on Editor" || !strings.Contains(m.Text, "Do we still need") || !strings.Contains(m.Text, "Stop emails about licences") {
		t.Fatalf("email: %s\n%s", m.Subject, m.Text)
	}
	ada.must("POST", base+"/comments", obj{"body": "Yes, for now."}, 201, nil)
	e.DrainJobs()
	eq(t, len(e.mailbox("ada@example.com")), 1, "nobody is told about their own comment")

	var list obj
	cat.get(base+"/comments", &list)
	eq(t, len(items(list)), 2, "everyone who sees the licence reads them")
	eq(t, items(list)[0]["canEdit"], any(false), "not Cat's")
	eq(t, items(list)[0]["canDelete"], any(false), "Cat does not manage licences")
	cid := str(c, "id")
	cat.must("PATCH", base+"/comments/"+cid, obj{"body": "Hijacked"}, 403, nil)
	cat.must("DELETE", base+"/comments/"+cid, nil, 403, nil)
	ada.must("PATCH", base+"/comments/"+cid, obj{"body": "Rewritten"}, 403, nil) // managers delete, they do not put words in mouths
	bob.must("PATCH", base+"/comments/"+cid, obj{"body": "Do we need all seats?"}, 200, &c)
	if str(c, "editedAt") == "" || str(c, "body") != "Do we need all seats?" {
		t.Fatalf("edited: %v", c)
	}
	bob.must("PATCH", "/api/v1/licences/"+str(hidden, "id")+"/comments/"+cid, obj{"body": "x"}, 404, nil)
	ada.must("DELETE", base+"/comments/"+cid, nil, 204, nil)
	var detail obj
	bob.get(base, &detail)
	eq(t, detail["commentCount"], any(1.0), "count on the licence")
	bob.must("GET", "/api/v1/licences/"+str(hidden, "id")+"/comments", nil, 404, nil)
	bob.must("POST", "/api/v1/licences/"+str(hidden, "id")+"/comments", obj{"body": "x"}, 404, nil)

	// Files: managing licences to add and remove, seeing the licence to download.
	eq(t, bob.upload(base+"/attachments", "x.txt", "x").Status, 403, "members cannot attach")
	up := ada.upload(base+"/attachments", `C:\contracts\editor.html`, "<script>alert(1)</script>")
	eq(t, up.Status, 201, "uploaded")
	file := up.JSON()
	eq(t, str(file, "filename"), "editor.html", "only the file's name is kept")
	eq(t, str(file, "uploader", "displayName"), "Ada", "uploader")
	eq(t, ada.upload(base+"/attachments", "big.bin", strings.Repeat("x", 1<<20+1)).Status, 413, "size limit")
	bob.get(base, &detail)
	eq(t, len(detail["attachments"].([]any)), 1, "listed on the licence")
	r := bob.get(str(file, "url"), nil)
	eq(t, string(r.Body), "<script>alert(1)</script>", "content")
	eq(t, r.Header.Get("Content-Security-Policy"), "sandbox", "never runs here")
	if d := r.Header.Get("Content-Disposition"); !strings.HasPrefix(d, "attachment") || !strings.Contains(d, "editor.html") {
		t.Fatalf("disposition: %q", d)
	}
	fileID := str(file, "id")
	bob.must("DELETE", "/api/v1/licence-attachments/"+fileID, nil, 403, nil)
	hid := ada.upload("/api/v1/licences/"+str(hidden, "id")+"/attachments", "secret.txt", "secret").JSON()
	bob.must("GET", "/api/v1/licence-attachments/"+str(hid, "id"), nil, 404, nil)
	bob.must("DELETE", "/api/v1/licence-attachments/"+str(hid, "id"), nil, 404, nil)

	stored := func(licence string) int {
		var keys []string
		rows, err := e.Pool.Query(context.Background(), `SELECT object_key FROM licence_attachments WHERE licence_id = $1`, licence)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			_ = rows.Scan(&k)
			keys = append(keys, k)
		}
		n := 0
		for _, k := range keys {
			if rc, _, err := e.App.Tracker.Storage.Open(context.Background(), k, "f"); err == nil {
				_ = rc.Close()
				n++
			}
		}
		return n
	}
	key := func(attachment string) string {
		var k string
		if err := e.Pool.QueryRow(context.Background(), `SELECT object_key FROM licence_attachments WHERE id = $1`, attachment).Scan(&k); err != nil {
			t.Fatal(err)
		}
		return k
	}
	gone := func(k, why string) {
		t.Helper()
		if rc, _, err := e.App.Tracker.Storage.Open(context.Background(), k, "f"); err == nil {
			_ = rc.Close()
			t.Fatalf("%s: the stored file is still there", why)
		}
	}
	eq(t, stored(id), 1, "one file stored")
	first := key(fileID)
	ada.must("DELETE", "/api/v1/licence-attachments/"+fileID, nil, 204, nil)
	gone(first, "removed")
	bob.must("GET", "/api/v1/licence-attachments/"+fileID, nil, 404, nil)

	// The stored files go with the licence and with the project.
	second := key(str(ada.upload(base+"/attachments", "invoice.txt", "42").JSON(), "id"))
	ada.must("DELETE", base, nil, 204, nil)
	gone(second, "licence deleted")
	eq(t, e.count(`SELECT count(*) FROM licence_comments`), 0, "comments go with the licence")
	third := key(str(hid, "id"))
	ada.must("DELETE", "/api/v1/projects/SEC", nil, 204, nil)
	gone(third, "project deleted")
	for action, want := range map[string]int{"licence.attachment.add": 3, "licence.attachment.remove": 1} {
		eq(t, e.count(`SELECT count(*) FROM audit_events WHERE action = $1`, action), want, action)
	}
}

func TestLicenceReminderDelivery(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	ada := e.login("ada@example.com", "Ada")
	bob := e.login("bob@example.com", "Bob")
	ada.must("POST", "/api/v1/projects", obj{"key": "IT", "name": "IT", "template": "kanban", "licences": true}, 201, nil)
	now := time.Date(2030, 1, 1, 9, 0, 0, 0, time.UTC)
	e.App.Licences.Now = func() time.Time { return now }
	run := func(kind string) {
		t.Helper()
		if err := e.App.RunJob(ctx, kind, []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		e.DrainJobs()
	}
	add := func(name string, days int) {
		t.Helper()
		ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": name, "ownerId": bob.id(), "renewalDate": now.AddDate(0, 0, days).Format("2006-01-02")}, 201, nil)
	}

	// Licences is one of the kinds people choose a delivery for; immediately unless changed.
	var s obj
	bob.get("/api/v1/me/email-notifications", &s)
	eq(t, deliveryOf(s, "licences"), "immediate", "default")
	add("Editor", 20)
	run("licence_renewals")
	msgs := e.mailbox("bob@example.com")
	eq(t, len(msgs), 1, "right away")
	if m := msgs[0]; !strings.Contains(m.Text, "Stop emails about licences") || !strings.Contains(m.HTML, "Open the licence") || m.Headers["List-Unsubscribe"] == "" {
		t.Fatalf("reminder: %s\n%v", m.Text, m.Headers)
	}

	// In the digest: nothing now, a Licences section when the digest goes out.
	bob.must("PATCH", "/api/v1/me/email-notifications", obj{"preferences": []obj{{"kind": "licences", "delivery": "digest"}}}, 200, nil)
	add("CAD", 25)
	run("licence_renewals")
	eq(t, len(e.mailbox("bob@example.com")), 1, "waits for the digest")
	e.exec(`UPDATE notifications SET created_at = created_at - interval '2 days' WHERE email_delivery = 'digest'`)
	run("email_digests")
	msgs = e.mailbox("bob@example.com")
	eq(t, len(msgs), 2, "digest sent")
	d := msgs[1]
	eq(t, d.Subject, "Daily digest: 1 update", "digest subject")
	for _, want := range []string{"Licences", "CAD renews in 25 days", e.Cfg.PublicURL + "/projects/IT/licences?licence="} {
		if !strings.Contains(d.Text, want) || !strings.Contains(d.HTML, strings.ReplaceAll(want, "&", "&amp;")) {
			t.Fatalf("digest lacks %q:\n%s", want, d.Text)
		}
	}
	run("email_digests")
	eq(t, len(e.mailbox("bob@example.com")), 2, "once")

	// A digest line about a project the person can no longer see is left out.
	add("Vault", 28)
	run("licence_renewals")
	ada.must("PATCH", "/api/v1/projects/IT", obj{"access": "private"}, 200, nil)
	e.exec(`UPDATE notifications SET created_at = created_at - interval '2 days' WHERE email_delivery = 'digest'`)
	run("email_digests")
	eq(t, len(e.mailbox("bob@example.com")), 2, "not about a project out of sight")
	ada.must("PATCH", "/api/v1/projects/IT", obj{"access": "open"}, 200, nil)

	// Off: the notification in the app only.
	bob.must("PATCH", "/api/v1/me/email-notifications", obj{"preferences": []obj{{"kind": "licences", "delivery": "off"}}}, 200, nil)
	add("Mail", 29)
	run("licence_renewals")
	run("email_digests")
	eq(t, len(e.mailbox("bob@example.com")), 2, "off")
	eq(t, e.count(`SELECT count(*) FROM notifications WHERE kind = 'licences'`), 4, "all four in the app")
}

func TestLicenceSlackMessages(t *testing.T) {
	e, slack := newSlackEnv(t)
	ada := e.login("ada@example.com", "Ada")
	bob := e.login("bob@example.com", "Bob")
	ada.must("POST", "/api/v1/projects", obj{"key": "IT", "name": "IT", "template": "kanban", "licences": true}, 201, nil)
	connectSlack(t, ada)
	slack.emails["UADA"], slack.emails["UBOB"] = "ada@example.com", "bob@example.com"
	slack.take("")
	now := time.Date(2030, 1, 1, 9, 0, 0, 0, time.UTC)
	e.App.Licences.Now = func() time.Time { return now }
	var l obj
	ada.must("POST", "/api/v1/projects/IT/licences", obj{"name": "Editor", "ownerId": bob.id(), "renewalDate": "2030-01-21"}, 201, &l)
	if err := e.App.RunJob(context.Background(), "licence_renewals", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	e.DrainJobs()
	dms := slack.take("chat.postMessage")
	eq(t, len(dms), 1, "the owner is told in Slack")
	eq(t, str(dms[0].Body, "channel"), "UBOB", "as a direct message")
	raw, _ := json.Marshal(dms[0].Body)
	for _, want := range []string{"Editor renews in 20 days", "/projects/IT/licences?licence=" + str(l, "id"), "Licences"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("message lacks %q: %s", want, raw)
		}
	}

	// A comment reaches the owner the same way; turning the kind off in Slack stops it.
	ada.must("POST", "/api/v1/licences/"+str(l, "id")+"/comments", obj{"body": "Shall we renew?"}, 201, nil)
	e.DrainJobs()
	dms = slack.take("chat.postMessage")
	eq(t, len(dms), 1, "comment")
	if raw, _ := json.Marshal(dms[0].Body); !strings.Contains(string(raw), "Ada commented on Editor") || !strings.Contains(string(raw), "Shall we renew?") {
		t.Fatalf("comment message: %s", raw)
	}
	bob.must("PATCH", "/api/v1/me/slack-notifications", obj{"preferences": []obj{{"kind": "licences", "enabled": false}}}, 200, nil)
	ada.must("POST", "/api/v1/licences/"+str(l, "id")+"/comments", obj{"body": "Ping"}, 201, nil)
	e.DrainJobs()
	eq(t, len(slack.take("chat.postMessage")), 0, "off in Slack")
}

func TestLicenceMCPTools(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada")
	bob := e.login("bob@example.com", "Bob")
	ada.must("POST", "/api/v1/projects", obj{"key": "IT", "name": "IT", "template": "kanban", "licences": true}, 201, nil)
	var tok obj
	ada.must("POST", "/api/v1/me/tokens", obj{"name": "mcp", "scopes": []string{"read", "write"}, "expiresInDays": 1}, 201, &tok)
	cs := e.mcpSession(t, str(tok, "token"))

	// A licence key is not something these tools take.
	if _, isErr := call(t, cs, "create_licence", obj{"projectKey": "IT", "name": "Keyed", "key": "AAAA-BBBB-CCCC-DDDD"}); !isErr {
		t.Fatal("create_licence took a key")
	}
	if _, isErr := call(t, cs, "update_licence", obj{"id": "00000000-0000-4000-8000-000000000000", "key": "ZZZZ"}); !isErr {
		t.Fatal("update_licence took a key")
	}
	out := mustCall(t, cs, "create_licence", obj{
		"projectKey": "IT", "name": "Editor Pro", "vendor": "Acme", "model": "named", "seatsPurchased": 2, "cost": 10, "currency": "EUR",
		"costBasis": "per_seat", "billingPeriod": "monthly", "renewalDate": "2031-06-30", "owner": "bob@example.com",
	})
	wantContains(t, out, "Added Editor Pro to the licences of IT")
	var reg obj
	ada.get("/api/v1/projects/IT/licences", &reg)
	l := items(reg)[0]
	id := str(l, "id")
	eq(t, str(l, "owner", "email"), "bob@example.com", "owner resolved by email")
	eq(t, l["hasKey"], any(false), "a key cannot be set over MCP")
	wantContains(t, mustCall(t, cs, "list_licences", obj{}), id+" IT — Editor Pro (Acme)")

	mustCall(t, cs, "update_licence", obj{"id": id, "status": "trial", "seatsPurchased": 3, "clear": []string{"owner", "renewalDate"}})
	l = obj{}
	ada.get("/api/v1/licences/"+id, &l)
	eq(t, str(l, "status"), "trial", "status")
	eq(t, l["seatsPurchased"], any(3.0), "seats")
	eq(t, l["hasKey"], any(false), "still no key")
	if l["owner"] != nil || l["renewalDate"] != nil {
		t.Fatalf("cleared: %v", l)
	}
	if _, isErr := call(t, cs, "update_licence", obj{"id": id, "clear": []string{"name"}}); !isErr {
		t.Fatal("clearing a required field is refused")
	}

	wantContains(t, mustCall(t, cs, "assign_licence_seat", obj{"id": id, "user": "bob@example.com"}), "1 of 3 seats are used")
	mustCall(t, cs, "assign_licence_seat", obj{"id": id, "name": "Sam Holder", "email": "sam@example.org"})
	mustCall(t, cs, "comment_on_licence", obj{"id": id, "body": "Trial ends in **March**."})
	ada.must("PATCH", "/api/v1/licences/"+id, obj{"key": "AAAA-BBBB-CCCC-DDDD"}, 200, nil)
	got := mustCall(t, cs, "get_licence", obj{"id": id})
	wantContains(t, got, "IT — Editor Pro (Acme)", "Status: trial", "Seats used: 2", "- Bob <bob@example.com>", "- Sam Holder <sam@example.org>", "Trial ends in **March**.", "A licence key is stored")
	if strings.Contains(got, "AAAA") || strings.Contains(got, "DDDD") {
		t.Fatalf("get_licence gives the key away: %s", got)
	}
	if out, isErr := call(t, cs, "remove_licence_seat", obj{"id": id, "holder": "Nobody"}); !isErr || !strings.Contains(out, "get_licence lists the holders") {
		t.Fatalf("unknown holder: %s", out)
	}
	wantContains(t, mustCall(t, cs, "remove_licence_seat", obj{"id": id, "holder": "sam@example.org"}), "from Sam Holder")
	ada.get("/api/v1/licences/"+id, &l)
	eq(t, len(l["seats"].([]any)), 1, "one seat left")
	if _, isErr := call(t, cs, "get_licence", obj{"id": "nope"}); !isErr {
		t.Fatal("ids are checked")
	}

	// The same permissions as the app; a read-only token cannot change anything.
	bob.must("POST", "/api/v1/me/tokens", obj{"name": "mcp", "scopes": []string{"read", "write"}, "expiresInDays": 1}, 201, &tok)
	bs := e.mcpSession(t, str(tok, "token"))
	wantContains(t, mustCall(t, bs, "get_licence", obj{"id": id}), "Editor Pro")
	if out, isErr := call(t, bs, "update_licence", obj{"id": id, "status": "cancelled"}); !isErr || !strings.Contains(out, "licence.manage") {
		t.Fatalf("members cannot change licences: %s", out)
	}
	mustCall(t, bs, "comment_on_licence", obj{"id": id, "body": "Noted"})
	ada.must("POST", "/api/v1/me/tokens", obj{"name": "ro", "scopes": []string{"read"}, "expiresInDays": 1}, 201, &tok)
	if _, isErr := call(t, e.mcpSession(t, str(tok, "token")), "comment_on_licence", obj{"id": id, "body": "x"}); !isErr {
		t.Fatal("a read-only token cannot comment")
	}
}
