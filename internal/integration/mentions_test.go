package integration

import (
	"context"
	"strings"
	"testing"
)

// mentionOf writes the stored mention of a signed-in person, as the editor does.
func mentionOf(c *Client) string {
	return "[@" + str(c.Me, "displayName") + "](mention:" + c.id() + ")"
}

// notesOf lists a person's in-app notifications of one kind, newest first.
func notesOf(c *Client, kind string) []obj {
	c.e.t.Helper()
	var res struct {
		Items []obj `json:"items"`
	}
	c.get("/api/v1/notifications", &res)
	var out []obj
	for _, n := range res.Items {
		if str(n, "kind") == kind {
			out = append(out, n)
		}
	}
	return out
}

// mentionsOf counts the "mentioned" notifications anyone holds, by user id (for people who can't sign in here).
func (e *Env) mentionsOf(userID string) int {
	e.t.Helper()
	var n int
	if err := e.Pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE user_id = $1 AND kind = 'mentioned'`, userID).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestMentions(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada Admin")
	mel := e.login("mel@example.com", "Mel Member")
	kim := e.login("kim@example.com", "Kim Keen")
	bob := e.login("bob@example.com", "Bob Outsider")
	ada.must("POST", "/api/v1/projects", obj{"key": "MEN", "name": "Mentions", "template": "kanban", "access": "private"}, 201, nil)
	for _, c := range []*Client{mel, kim} {
		ada.must("POST", "/api/v1/projects/MEN/members", obj{"userId": c.id(), "roleKey": "member"}, 201, nil)
	}
	var bot obj
	ada.must("POST", "/api/v1/admin/users", obj{"kind": "service", "displayName": "CI bot"}, 201, &bot)
	botMention := "[@CI bot](mention:" + str(bot, "id") + ")"

	// Mel is assigned, so she'd hear about comments anyway.
	ada.createIssue("MEN", "task", "Rotate the signing keys", obj{"assigneeId": mel.id()})
	e.DrainJobs()

	// A comment mentioning Mel tells her once, as a mention (not also as a comment). Bob can't
	// browse the project, the bot is a service account and Ada wrote it: none of them hear.
	var c obj
	ada.must("POST", "/api/v1/issues/MEN-1/comments", obj{"body": "Over to you " + mentionOf(mel) + ", cc " + mentionOf(bob) + " " + botMention + " " + mentionOf(ada)}, 201, &c)
	e.DrainJobs()
	notes := notesOf(mel, "mentioned")
	eq(t, len(notes), 1, "mel is told about the mention")
	eq(t, str(notes[0], "title"), "MEN-1: Rotate the signing keys", "title")
	eq(t, str(notes[0], "body"), "Over to you @Mel Member, cc @Bob Outsider @CI bot @Ada Admin", "body reads as plain text")
	eq(t, len(notesOf(mel, "commented")), 0, "not told again as a comment")
	eq(t, e.mentionsOf(bob.id()), 0, "no access: no mention")
	eq(t, e.mentionsOf(str(bot, "id")), 0, "service accounts: no mention")
	eq(t, e.mentionsOf(ada.id()), 0, "never your own")

	// Mentions are emailed right away by default.
	e.flushEmails()
	msgs := e.mailbox("mel@example.com")
	eq(t, len(msgs), 1, "one email for the assignment and the mention")
	for _, want := range []string{"Mentioned you", "Over to you @Mel Member"} {
		if !strings.Contains(msgs[0].Text, want) {
			t.Fatalf("email lacks %q:\n%s", want, msgs[0].Text)
		}
	}
	if strings.Contains(msgs[0].Text, "mention:") || strings.Contains(msgs[0].HTML, "mention:") {
		t.Fatalf("email shows the mention syntax:\n%s", msgs[0].Text)
	}

	// A comment without a mention reaches Mel as a comment again.
	ada.must("POST", "/api/v1/issues/MEN-1/comments", obj{"body": "Keys rotate monthly."}, 201, nil)
	e.DrainJobs()
	eq(t, len(notesOf(mel, "commented")), 1, "ordinary comment")

	// Editing tells only the people the edit adds; saving again tells nobody.
	edited := str(c, "body") + " and " + mentionOf(kim)
	ada.must("PATCH", "/api/v1/comments/"+str(c, "id"), obj{"body": edited}, 200, nil)
	ada.must("PATCH", "/api/v1/comments/"+str(c, "id"), obj{"body": edited + " (typo)"}, 200, nil)
	e.DrainJobs()
	eq(t, len(notesOf(kim, "mentioned")), 1, "kim added by the edit")
	eq(t, len(notesOf(mel, "mentioned")), 1, "mel not told twice")

	// Mentions in code are examples, not mentions.
	ada.must("POST", "/api/v1/issues/MEN-1/comments", obj{"body": "Write `" + mentionOf(kim) + "` to mention someone:\n\n```\n" + mentionOf(kim) + "\n```"}, 201, nil)
	e.DrainJobs()
	eq(t, len(notesOf(kim, "mentioned")), 1, "code is not a mention")

	// Descriptions: on create, and only new mentions on update.
	ada.createIssue("MEN", "task", "Audit access", obj{"description": "Needs " + mentionOf(kim)})
	ada.must("PATCH", "/api/v1/issues/MEN-2", obj{"description": "Needs " + mentionOf(kim) + " and " + mentionOf(mel)}, 200, nil)
	ada.must("PATCH", "/api/v1/issues/MEN-2", obj{"summary": "Audit access (Q3)"}, 200, nil)
	e.DrainJobs()
	eq(t, len(notesOf(kim, "mentioned")), 2, "kim: description on create")
	eq(t, len(notesOf(mel, "mentioned")), 2, "mel: added to the description")

	// A transition's comment mentions too.
	var trs []obj
	ada.get("/api/v1/issues/MEN-2/transitions", &trs)
	ada.must("POST", "/api/v1/issues/MEN-2/transitions", obj{"transitionId": str(trs[0], "id"), "comment": "Starting, " + mentionOf(kim)}, 200, nil)
	e.DrainJobs()
	eq(t, len(notesOf(kim, "mentioned")), 3, "kim: transition comment")

	// People mentioning themselves aren't told.
	kim.must("POST", "/api/v1/issues/MEN-2/comments", obj{"body": "Note to self " + mentionOf(kim)}, 201, nil)
	e.DrainJobs()
	eq(t, len(notesOf(kim, "mentioned")), 3, "not your own mention")

	// Mentions turned off by email preference still show in the app.
	kim.must("PATCH", "/api/v1/me/email-notifications", obj{"preferences": []obj{{"kind": "mentioned", "delivery": "off"}}}, 200, nil)
	ada.must("POST", "/api/v1/issues/MEN-2/comments", obj{"body": "Thanks " + mentionOf(kim)}, 201, nil)
	before := len(e.mailbox("kim@example.com"))
	e.flushEmails()
	eq(t, len(notesOf(kim, "mentioned")), 4, "in the app")
	eq(t, len(e.mailbox("kim@example.com")), before, "no email")
}

func TestMentionsServiceDesk(t *testing.T) {
	e := newEnv(t)
	admin, agent := serviceDesk(t, e, "HLP")
	cy := admin.addCustomer("HLP", "cy@customer.test", "Cy Customer")
	rt := admin.requestType("HLP", "Get IT help")

	// The help centre can't mention: a customer's text never notifies anyone.
	r := cy.raise("HLP", str(rt, "id"), obj{"summary": "Laptop won't boot", "description": "Please ask " + mentionOf(agent)})
	key := str(r, "key")
	cy.must("POST", "/api/v1/portal/requests/"+key+"/comments", obj{"body": "Any news " + mentionOf(agent) + "?"}, 201, nil)
	e.DrainJobs()
	eq(t, e.mentionsOf(agent.id()), 0, "no mentions from the portal")

	// Agents mention agents. Customers can't browse the project, so mentioning one does nothing,
	// in an internal note or a reply.
	agent.must("POST", "/api/v1/issues/"+key+"/comments", obj{"body": "Hardware? " + mentionOf(admin) + " " + mentionOf(cy), "visibility": "internal"}, 201, nil)
	agent.must("POST", "/api/v1/issues/"+key+"/comments", obj{"body": "Thanks " + mentionOf(cy) + ", we're on it.", "visibility": "public"}, 201, nil)
	e.DrainJobs()
	eq(t, len(notesOf(admin, "mentioned")), 1, "agent mentioned")
	eq(t, e.mentionsOf(cy.id()), 0, "customers are never mentioned")

	// The portal returns the reply as written; the help centre shows the mention as a plain name.
	var detail obj
	cy.get("/api/v1/portal/requests/"+key, &detail)
	found := false
	for _, c := range detail["comments"].([]any) {
		if body := str(c.(map[string]any), "body"); strings.Contains(body, "Thanks") {
			found = true
			eq(t, strings.Contains(body, "mention:"+cy.id()), true, "stored as written")
		}
	}
	eq(t, found, true, "reply visible in the portal")
}
