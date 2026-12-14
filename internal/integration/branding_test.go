package integration

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/workflowproj/workflow/internal/mail"
)

// A 1x1 PNG, and things that are not logos.
const (
	tinyPNG = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\xcf\xc0\x00\x00\x03\x01\x01\x00\xc9\xfe\x92\xef\x00\x00\x00\x00IEND\xaeB`\x82"
	tinyGIF = "GIF89a\x01\x00\x01\x00\x00\x00\x00;"
	evilSVG = `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`
)

// TestBranding covers the organisation's branding and a project's: who sets them, what a
// logo may be, that signed-out pages and customers can read them, and that emails wear them.
func TestBranding(t *testing.T) {
	e := newEnv(t)
	ada := e.login("ada@example.com", "Ada Admin")
	mel := e.login("mel@example.com", "Mel Member")
	anon := e.anon()

	// Defaults, readable signed out.
	var b obj
	anon.get("/api/v1/branding", &b)
	eq(t, str(b, "productName"), "Workflow", "default name")
	if _, ok := b["color"]; ok || b["logoUrl"] != nil {
		t.Fatalf("default branding has a colour or logo: %v", b)
	}

	// Only organisation admins change it; values are checked.
	mel.must("PATCH", "/api/v1/admin/branding", obj{"productName": "Mel's"}, 403, nil)
	mel.uploadWith("PUT", "/api/v1/admin/branding/logo", "logo.png", tinyPNG)
	anon.get("/api/v1/branding", &b)
	eq(t, str(b, "productName"), "Workflow", "a member changed nothing")
	for _, bad := range []obj{{"color": "red"}, {"color": "#12345"}, {"color": "#2563eb;}body{display:none"}, {"productName": strings.Repeat("x", 41)}, {"loginMessage": strings.Repeat("x", 501)}} {
		ada.must("PATCH", "/api/v1/admin/branding", bad, 400, nil)
	}
	ada.must("PATCH", "/api/v1/admin/branding", obj{"productName": "  Acme   Desk ", "color": "#0F766E", "loginMessage": "Staff only.\nAsk IT for access."}, 200, &b)
	eq(t, str(b, "productName"), "Acme Desk", "name tidied")
	eq(t, str(b, "color"), "#0f766e", "colour lower-cased")
	eq(t, str(b, "loginMessage"), "Staff only.\nAsk IT for access.", "message")

	// A logo is an image by its content, of a kind browsers and mail clients draw, and small.
	for name, content := range map[string]string{"logo.svg": evilSVG, "logo.png": "<html><script>alert(1)</script></html>", "empty.png": ""} {
		if r := ada.uploadWith("PUT", "/api/v1/admin/branding/logo", name, content); r.Status != 400 {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
	if r := ada.uploadWith("PUT", "/api/v1/admin/branding/logo", "big.png", tinyPNG+strings.Repeat("\x00", 513<<10)); r.Status != 413 {
		t.Errorf("large logo: %d %s", r.Status, r.Body)
	}
	r := ada.uploadWith("PUT", "/api/v1/admin/branding/logo", "logo.png", tinyPNG)
	eq(t, r.Status, 200, "logo upload: "+string(r.Body))
	first := str(r.JSON(), "logoUrl")
	if !strings.HasPrefix(first, "/api/v1/logos/") {
		t.Fatalf("logoUrl = %q", first)
	}
	// Anyone with its address loads it, as an image and nothing else.
	img := anon.do("GET", first, nil)
	eq(t, img.Status, 200, "logo signed out")
	eq(t, img.Header.Get("Content-Type"), "image/png", "logo type")
	eq(t, string(img.Body), tinyPNG, "logo bytes")
	eq(t, img.Header.Get("X-Content-Type-Options"), "nosniff", "nosniff")
	if !strings.Contains(img.Header.Get("Content-Security-Policy"), "sandbox") || !strings.Contains(img.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("logo headers: %v", img.Header)
	}
	// Replacing it gives a new address and drops the old image.
	r = ada.uploadWith("PUT", "/api/v1/admin/branding/logo", "logo.gif", tinyGIF)
	second := str(r.JSON(), "logoUrl")
	if second == first || second == "" {
		t.Fatalf("replaced logo keeps its address: %q", second)
	}
	anon.must("GET", first, nil, 404, nil)
	eq(t, anon.do("GET", second, nil).Header.Get("Content-Type"), "image/gif", "second logo type")
	anon.must("GET", "/api/v1/logos/not-a-uuid", nil, 400, nil)

	// A project's colour and logo: project admins.
	ada.must("POST", "/api/v1/projects", obj{"key": "HRB", "name": "People team", "template": "service", "deskStarter": "hr"}, 201, nil)
	ada.must("POST", "/api/v1/projects/HRB/members", obj{"userId": mel.id(), "roleKey": "member"}, 201, nil)
	mel.must("PATCH", "/api/v1/projects/HRB", obj{"color": "#be123c"}, 403, nil)
	if r := mel.uploadWith("PUT", "/api/v1/projects/HRB/logo", "logo.png", tinyPNG); r.Status != 403 {
		t.Errorf("member uploads a project logo: %d", r.Status)
	}
	ada.must("PATCH", "/api/v1/projects/HRB", obj{"color": "nope"}, 400, nil)
	var p obj
	ada.must("PATCH", "/api/v1/projects/HRB", obj{"color": "#BE123C"}, 200, &p)
	eq(t, str(p, "color"), "#be123c", "project colour")
	if r := ada.uploadWith("PUT", "/api/v1/projects/HRB/logo", "logo.svg", evilSVG); r.Status != 400 {
		t.Errorf("svg project logo: %d", r.Status)
	}
	// A real picture this time (8x4), so that emails can carry it.
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewNRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	r = ada.uploadWith("PUT", "/api/v1/projects/HRB/logo", "logo.png", pic.String())
	eq(t, r.Status, 200, "project logo: "+string(r.Body))
	projectLogo := str(r.JSON(), "logoUrl")
	var list []obj
	mel.get("/api/v1/projects", &list)
	eq(t, str(list[0], "logoUrl"), projectLogo, "the project list carries the logo")
	eq(t, str(list[0], "color"), "#be123c", "and the colour")

	// The help centre wears the project's look and the desk's banner heading; customers can
	// load the branding and the logos, and still nothing else.
	ada.must("PATCH", "/api/v1/projects/HRB/service-desk", obj{"portalHeading": "  How can the People team help? "}, 200, nil)
	eve := ada.addCustomer("HRB", "eve@example.com", "Eve Employee")
	var desk obj
	eve.get("/api/v1/portal/projects/HRB", &desk)
	eq(t, str(desk, "heading"), "How can the People team help?", "banner heading")
	eq(t, str(desk, "color"), "#be123c", "desk colour")
	eq(t, str(desk, "logoUrl"), projectLogo, "desk logo")
	var desks []obj
	eve.get("/api/v1/portal/projects", &desks)
	eq(t, str(desks[0], "logoUrl"), projectLogo, "desk list logo")
	eve.get("/api/v1/branding", &b)
	eq(t, str(b, "productName"), "Acme Desk", "customers read the branding")
	eve.must("GET", projectLogo, nil, 200, nil)
	eve.must("GET", "/api/v1/projects", nil, 403, nil)
	eve.must("PATCH", "/api/v1/admin/branding", obj{"productName": "x"}, 403, nil)

	// Emails. A notification to staff wears the organisation's name, logo and colour (made
	// readable: #0f766e already is on white).
	webp, err := base64.StdEncoding.DecodeString(webpLogo)
	if err != nil {
		t.Fatal(err)
	}
	r = ada.uploadWith("PUT", "/api/v1/admin/branding/logo", "logo.webp", string(webp))
	eq(t, r.Status, 200, "webp logo: "+string(r.Body))
	second = str(r.JSON(), "logoUrl")
	eq(t, anon.do("GET", second, nil).Header.Get("Content-Type"), "image/webp", "the site still serves the WebP")
	ada.createProject("KAN", "kanban")
	ada.must("POST", "/api/v1/projects/KAN/members", obj{"userId": mel.id(), "roleKey": "member"}, 201, nil)
	ada.createIssue("KAN", "task", "Order chairs", obj{"assigneeId": mel.id()})
	e.DrainJobs()
	e.flushEmails()
	staff := e.mailText("mel@example.com")
	for _, want := range []string{`alt="Acme Desk"`, "#0f766e"} {
		if !strings.Contains(staff, want) {
			t.Errorf("staff email lacks %q", want)
		}
	}
	// Emails carry the logo inside them, as a small PNG, and never link to this server for it:
	// a private install's address is out of a mail service's reach, and not every mail client
	// draws WebP.
	carriesLogo(t, "staff email", lastMail(t, e, "mel@example.com"), 112, 56)
	var sent obj
	ada.must("POST", "/api/v1/admin/email/test", nil, 200, &sent)
	carriesLogo(t, "test email", lastMail(t, e, "ada@example.com"), 112, 56)
	if strings.Contains(staff, "#2563eb") {
		t.Error("staff email still has the default colour")
	}
	// A service desk's emails wear its project's logo and colour.
	rt := ada.requestType("HRB", "Ask HR a question")
	eve.raise("HRB", str(rt, "id"), obj{"summary": "How many days of leave do I have?"})
	cust := e.mailText("eve@example.com")
	for _, want := range []string{"#be123c", "Your People team account"} {
		if !strings.Contains(cust, want) {
			t.Errorf("customer email lacks %q", want)
		}
	}
	// The project's 8x4 logo, not the organisation's.
	for _, m := range e.mailTo("eve@example.com") {
		carriesLogo(t, "desk email "+m.Subject, m.Message, 8, 4)
	}
	// A logo no picture can be made of leaves the name in its place, not a broken image.
	r = ada.uploadWith("PUT", "/api/v1/admin/branding/logo", "logo.gif", tinyGIF)
	eq(t, r.Status, 200, "gif logo: "+string(r.Body))
	second = str(r.JSON(), "logoUrl")
	ada.must("POST", "/api/v1/admin/email/test", nil, 200, &sent)
	if m := lastMail(t, e, "ada@example.com"); len(m.Inline) != 0 || strings.Contains(m.HTML, "<img") || !strings.Contains(m.HTML, "Acme Desk") {
		t.Errorf("email with an unreadable logo: %d inline images\n%s", len(m.Inline), m.HTML)
	}

	// Back to the defaults.
	b = obj{}
	ada.must("DELETE", "/api/v1/admin/branding/logo", nil, 200, &b)
	if b["logoUrl"] != nil {
		t.Errorf("logo not removed: %v", b)
	}
	anon.must("GET", second, nil, 404, nil)
	b = obj{}
	ada.must("PATCH", "/api/v1/admin/branding", obj{"productName": "", "color": "", "loginMessage": ""}, 200, &b)
	eq(t, str(b, "productName"), "Workflow", "name reset")
	if _, ok := b["color"]; ok {
		t.Errorf("colour not reset: %v", b)
	}
	p = obj{}
	ada.must("DELETE", "/api/v1/projects/HRB/logo", nil, 200, &p)
	if p["logoUrl"] != nil {
		t.Errorf("project logo not removed: %v", p)
	}
	anon.must("GET", projectLogo, nil, 404, nil)
	for _, a := range []string{"branding.update", "branding.logo", "project.logo", "project.color"} {
		if ada.auditActions()[a] == 0 {
			t.Errorf("audit lacks %s", a)
		}
	}
}

// A 240x120 lossless WebP.
const webpLogo = "UklGRjQAAABXRUJQVlA4TCgAAAAv78AdAA/wu/9D/P/tf/7jwUAmgqGB/i01MArwZ4no/wSUxNaY3wNf"

func lastMail(t *testing.T, e *Env, to string) mail.Message {
	t.Helper()
	msgs := e.mailTo(to)
	if len(msgs) == 0 {
		t.Fatalf("no email to %s", to)
	}
	return msgs[len(msgs)-1].Message
}

// carriesLogo checks that an email shows its logo from an image inside the email.
func carriesLogo(t *testing.T, what string, m mail.Message, w, h int) {
	t.Helper()
	if !strings.Contains(m.HTML, `src="cid:wfm-logo"`) || strings.Contains(m.HTML, "/api/v1/logos/") {
		t.Errorf("%s does not show the logo it carries:\n%s", what, m.HTML)
		return
	}
	if len(m.Inline) != 1 || m.Inline[0].CID != "wfm-logo" || m.Inline[0].ContentType != "image/png" {
		t.Errorf("%s: inline images %+v", what, m.Inline)
		return
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(m.Inline[0].Data))
	if err != nil || format != "png" || cfg.Width != w || cfg.Height != h {
		t.Errorf("%s: logo is %s %dx%d (%v), want png %dx%d", what, format, cfg.Width, cfg.Height, err, w, h)
	}
	if raw, err := m.Build("Workflow <wfm@example.com>", time.Now()); err != nil || !bytes.Contains(raw, []byte("Content-Id: <wfm-logo>")) && !bytes.Contains(raw, []byte("Content-ID: <wfm-logo>")) {
		t.Errorf("%s: the built message has no inline logo (%v)", what, err)
	}
}
