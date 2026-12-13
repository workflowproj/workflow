package integration

import (
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

// TestAddCustomerForSingleSignOn: where single sign-on is set up, someone added to a desk by
// email is told where to sign in instead of being asked to choose a password, and their first
// sign-in lands on that account by their verified email.
func TestAddCustomerForSingleSignOn(t *testing.T) {
	idp := newFakeIdP(t)
	e := oidcEnv(t, idp)
	_, agent := serviceDesk(t, e, "HR")

	// The default with a provider: single sign-on, no invitation and no link to choose a password.
	var added obj
	agent.must("POST", "/api/v1/projects/HR/customers", obj{"email": "Erin@Example.com", "displayName": "Erin Employee"}, 201, &added)
	eq(t, added["invited"], any(false), "no password invitation")
	eq(t, added["notified"], any(true), "told where to sign in")
	eq(t, added["emailed"], any(false), "no SMTP server in the tests")
	eq(t, str(added, "customer", "account"), "customer", "a customer account")
	msgs := e.mailTo("erin@example.com")
	eq(t, len(msgs), 1, "one welcome email")
	text := msgs[0].Text
	for _, want := range []string{"Aaron Agent added you to the HR Help help centre", "Sign in with Corp SSO as erin@example.com", "/portal/HR"} {
		if !strings.Contains(text, want) {
			t.Fatalf("welcome email lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "token=") || strings.Contains(text, "password to finish") {
		t.Fatalf("welcome email carries a link to choose a password:\n%s", text)
	}

	// Their first sign-in is matched by verified email: the same account, still a customer.
	erin := e.anon()
	idp.signIn(t, erin, "corp", jwt.MapClaims{"sub": "erin-1", "email": "erin@example.com", "email_verified": true, "name": "Erin Employee"})
	var me obj
	erin.get("/api/v1/me", &me)
	eq(t, str(me, "id"), str(added, "customer", "user", "id"), "the account that was added")
	eq(t, str(me, "orgRole"), "customer", "help centre only")
	var desks []obj
	erin.get("/api/v1/portal/projects", &desks)
	eq(t, len(desks), 1, "their desk")
	rt := agent.requestType("HR", "Get IT help")
	eq(t, str(erin.raise("HR", str(rt, "id"), obj{"summary": "A question about leave"}), "key"), "HR-1", "raised a request")

	// An unverified email does not claim an added account.
	agent.must("POST", "/api/v1/projects/HR/customers", obj{"email": "frank@example.com"}, 201, &added)
	loc := idp.signIn(t, e.anon(), "corp", jwt.MapClaims{"sub": "mallory", "email": "frank@example.com", "email_verified": false})
	if !strings.Contains(loc, "email_unverified") {
		t.Fatalf("unverified email signed in: %s", loc)
	}

	// Asking for a password invitation still works, and existing accounts are just added.
	added = obj{}
	agent.must("POST", "/api/v1/projects/HR/customers", obj{"email": "gina@example.com", "signIn": "invitation"}, 201, &added)
	eq(t, added["invited"], any(true), "invited")
	eq(t, added["notified"], any(false), "not the single sign-on notice")
	linkToken(t, e.mailTo("gina@example.com")[0], "invite")
	_, agent2 := serviceDesk(t, e, "IT2")
	added = obj{}
	agent2.must("POST", "/api/v1/projects/IT2/customers", obj{"email": "erin@example.com", "signIn": "sso"}, 201, &added)
	eq(t, added["notified"], any(false), "an existing account gets no email")
	welcomes := 0
	for _, m := range e.mailTo("erin@example.com") {
		if m.Subject == "Get help from IT2 Help" {
			welcomes++
		}
	}
	eq(t, welcomes, 0, "no welcome from the second desk")
	agent.must("POST", "/api/v1/projects/HR/customers", obj{"email": "x@example.com", "signIn": "magic"}, 400, nil)

	// Without password accounts there is no invitation to ask for.
	off := oidcEnv(t, idp, withEnv("WFM_LOCAL_LOGIN", "false"))
	_, a := serviceDesk(t, off, "HR")
	a.must("POST", "/api/v1/projects/HR/customers", obj{"email": "h@example.com", "signIn": "invitation"}, 400, nil)
	added = obj{}
	a.must("POST", "/api/v1/projects/HR/customers", obj{"email": "h@example.com"}, 201, &added)
	eq(t, added["notified"], any(true), "single sign-on by default")

	// Without a provider nothing changes: an invitation by default, and no single sign-on to ask for.
	plain := newEnv(t)
	_, b := serviceDesk(t, plain, "HR")
	b.must("POST", "/api/v1/projects/HR/customers", obj{"email": "i@example.com", "signIn": "sso"}, 400, nil)
	added = obj{}
	b.must("POST", "/api/v1/projects/HR/customers", obj{"email": "i@example.com"}, 201, &added)
	eq(t, added["invited"], any(true), "invited as before")
	eq(t, added["notified"], any(false), "no notice")
}
