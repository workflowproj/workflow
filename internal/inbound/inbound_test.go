package inbound

import (
	"strings"
	"testing"
)

// eml joins header and body lines with CRLF, as mail is sent.
func eml(lines ...string) []byte {
	return []byte(strings.Join(lines, "\r\n"))
}

func TestParseGmailReply(t *testing.T) {
	raw := eml(
		"Return-Path: <carol@customer.test>",
		"Delivered-To: help@desk.test",
		"From: Carol Customer <Carol@Customer.test>",
		"To: \"IT Help\" <help@desk.test>",
		"Cc: dan@customer.test",
		"Subject: Re: [HELP-12] Laptop won't start",
		"Date: Tue, 01 Dec 2026 10:00:00 +0000",
		"Message-ID: <CAF=abc123@mail.gmail.com>",
		"In-Reply-To: <req.xyz@workflow.test>",
		"References: <issue.1@workflow.test> <req.xyz@workflow.test>",
		"MIME-Version: 1.0",
		`Content-Type: multipart/alternative; boundary="b1"`,
		"",
		"--b1",
		`Content-Type: text/plain; charset="UTF-8"`,
		"",
		"It works now, thanks!",
		"",
		"On Tue, 1 Dec 2026 at 09:00, IT Help <help@desk.test> wrote:",
		"> ##- Reply above this line -##",
		"> We restarted the service.",
		"--b1",
		`Content-Type: text/html; charset="UTF-8"`,
		"",
		"<div>It works now, thanks!</div>",
		"--b1--",
	)
	m, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if m.MessageID != "CAF=abc123@mail.gmail.com" {
		t.Fatalf("MessageID = %q", m.MessageID)
	}
	if m.From.Email != "carol@customer.test" || m.From.Name != "Carol Customer" {
		t.Fatalf("From = %+v", m.From)
	}
	if strings.Join(m.InReplyTo, ",") != "req.xyz@workflow.test" || len(m.References) != 2 {
		t.Fatalf("threading = %v %v", m.InReplyTo, m.References)
	}
	if got := strings.Join(m.Recipients("Help@Desk.test"), ","); got != "help@desk.test,dan@customer.test" {
		t.Fatalf("Recipients = %s", got)
	}
	if got := StripQuoted(m.Text); got != "It works now, thanks!" {
		t.Fatalf("StripQuoted = %q", got)
	}
	if CleanSubject(m.Subject) != "[HELP-12] Laptop won't start" {
		t.Fatalf("CleanSubject = %q", CleanSubject(m.Subject))
	}
	if auto, why := m.Automated(); auto {
		t.Fatalf("a person's reply looks automated: %s", why)
	}
}

func TestParseOutlookHTMLOnly(t *testing.T) {
	raw := eml(
		"From: Dan <dan@customer.test>",
		"To: help@desk.test",
		"Subject: RE: AW: Printer",
		"Message-ID: <DB9PR@outlook.com>",
		"MIME-Version: 1.0",
		`Content-Type: text/html; charset="us-ascii"`,
		"",
		"<html><body><p>The printer on floor <b>3</b> is jammed again.</p>",
		"<p>Dan</p>",
		"<hr><p><b>From:</b> IT Help &lt;help@desk.test&gt;<br><b>Sent:</b> Monday, November 30, 2026 4:00 PM<br><b>Subject:</b> Printer</p>",
		"<p>Is it working?</p></body></html>",
	)
	m, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := StripQuoted(m.Text)
	if !strings.Contains(got, "is jammed again.\n\nDan") || strings.Contains(got, "Is it working") || strings.Contains(got, "Sent:") {
		t.Fatalf("StripQuoted(HTML) = %q", got)
	}
	if CleanSubject(m.Subject) != "Printer" {
		t.Fatalf("CleanSubject = %q", CleanSubject(m.Subject))
	}
}

func TestParseLatin1AttachmentsAndInline(t *testing.T) {
	raw := eml(
		"From: =?ISO-8859-1?Q?Ren=E9e?= <renee@customer.test>",
		"To: help@desk.test",
		"Subject: =?ISO-8859-1?Q?Caf=E9_machine?=",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="m1"`,
		"",
		"--m1",
		`Content-Type: multipart/related; boundary="r1"`,
		"",
		"--r1",
		`Content-Type: text/plain; charset="ISO-8859-1"`,
		"Content-Transfer-Encoding: quoted-printable",
		"",
		"La machine =E0 caf=E9 fuit.",
		"--r1",
		"Content-Type: image/png",
		"Content-Disposition: inline; filename=\"screenshot.png\"",
		"Content-ID: <img1@customer.test>",
		"Content-Transfer-Encoding: base64",
		"",
		"iVBORw0KGgo=",
		"--r1--",
		"--m1",
		`Content-Type: application/pdf; name="manual.pdf"`,
		`Content-Disposition: attachment; filename="manual.pdf"`,
		"Content-Transfer-Encoding: base64",
		"",
		"JVBERi0xLjQK",
		"--m1--",
	)
	m, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if m.From.Name != "Renée" || m.Subject != "Café machine" {
		t.Fatalf("decoded headers: %q %q", m.From.Name, m.Subject)
	}
	if m.Text != "La machine à café fuit." {
		t.Fatalf("Text = %q", m.Text)
	}
	if !strings.HasPrefix(m.MessageID, "sha256-") {
		t.Fatalf("a message without an id gets one from its content: %q", m.MessageID)
	}
	again, _ := Parse(raw)
	if again.MessageID != m.MessageID {
		t.Fatal("the content id should be stable")
	}
	names := []string{}
	for _, a := range m.Attachments {
		names = append(names, a.Filename+" "+a.ContentType)
	}
	if strings.Join(names, ",") != "manual.pdf application/pdf,screenshot.png image/png" {
		t.Fatalf("attachments = %v", names)
	}
}

func TestAutomated(t *testing.T) {
	base := []string{"From: Carol <carol@customer.test>", "To: help@desk.test", "Subject: x", "Content-Type: text/plain", ""}
	with := func(h ...string) *Message {
		lines := append(append([]string{}, h...), base...)
		m, err := Parse(eml(append(lines, "body")...))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	for name, m := range map[string]*Message{
		"auto-submitted": with("Auto-Submitted: auto-replied"),
		"bulk":           with("Precedence: bulk"),
		"junk":           with("Precedence: junk"),
		"x-autoreply":    with("X-Autoreply: yes"),
		"x-autorespond":  with("X-Autorespond: on"),
		"null sender":    with("Return-Path: <>"),
		"our own":        with(LoopHeader + ": HELP"),
	} {
		if auto, _ := m.Automated(); !auto {
			t.Errorf("%s: not seen as automated", name)
		}
	}
	for name, m := range map[string]*Message{
		"auto-submitted no": with("Auto-Submitted: no"),
		"mailing list":      with("Precedence: list", "List-Id: <help.customer.test>"),
		"return path":       with("Return-Path: <carol@customer.test>"),
	} {
		if auto, why := m.Automated(); auto {
			t.Errorf("%s: seen as automated (%s)", name, why)
		}
	}
	daemon, _ := Parse(eml("From: MAILER-DAEMON@mx.customer.test", "To: help@desk.test", "Subject: Undeliverable", "", "x"))
	if auto, _ := daemon.Automated(); !auto {
		t.Error("mailer-daemon not seen as automated")
	}
	report, _ := Parse(eml("From: postmaster@mx.test", "To: help@desk.test", `Content-Type: multipart/report; report-type=delivery-status; boundary="x"`, "", "--x", "Content-Type: text/plain", "", "failed", "--x--"))
	if auto, _ := report.Automated(); !auto {
		t.Error("a delivery report not seen as automated")
	}
}

func TestStripQuoted(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"marker": {"Thanks!\n\n##- Reply above this line -##\nYour request HELP-1 was updated", "Thanks!"},
		"wrapped wrote line": {
			"Yes please.\n\nOn Mon, 30 Nov 2026 at 16:00, IT Help <help@desk.test>\nwrote:\n> Shall we replace it?", "Yes please.",
		},
		"french":        {"Merci.\n\nLe lun. 30 nov. 2026 à 16:00, IT Help a écrit :\n> Bonjour", "Merci."},
		"original":      {"See below.\n\n-----Original Message-----\nFrom: x", "See below."},
		"underscores":   {"Done.\n\n________________________________\nFrom: IT Help\nSent: today", "Done."},
		"trailing >":    {"Agreed.\n\n> earlier\n> text", "Agreed."},
		"inline quotes": {"> Is it on?\nYes.\n> And plugged in?\nAlso yes.", "> Is it on?\nYes.\n> And plugged in?\nAlso yes."},
		"signature":     {"Fixed it myself.\n\n-- \nCarol\nAcme Ltd", "Fixed it myself."},
		"sent from":     {"On my way.\n\nSent from my iPhone", "On my way."},
		"only quoted":   {"On Mon, 30 Nov 2026, IT Help wrote:\n> hi", ""},
		"crlf":          {"Line one\r\nLine two\r\n\r\n> old", "Line one\nLine two"},
	}
	for name, c := range cases {
		if got := StripQuoted(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestCleanSubject(t *testing.T) {
	for in, want := range map[string]string{
		"Re: Re: Fwd: Help":       "Help",
		"RE[2]: Printer":          "Printer",
		"AW: WG: Drucker":         "Drucker",
		"  Spaced   out  ":        "Spaced out",
		"Re:":                     "",
		"Regarding the VPN":       "Regarding the VPN",
		"[HELP-3] Re: still down": "[HELP-3] Re: still down",
	} {
		if got := CleanSubject(in); got != want {
			t.Errorf("CleanSubject(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEscapeMarkdown(t *testing.T) {
	for in, want := range map[string]string{
		"# not a heading":             `\# not a heading`,
		"- not a list\n1. nor this":   "\\- not a list\\\n1\\. nor this",
		"*bold* _it_ `code` ~x~ a|b":  `\*bold\* \_it\_ \` + "`" + `code\` + "`" + ` \~x\~ a\|b`,
		"[@Ada](mention:123) <b>hi":   `\[@Ada\](mention:123) \<b\>hi`,
		"see https://x.test/a_b*c ok": "see https://x.test/a_b*c ok",
		// A word that starts like an address can't smuggle in a link, an image or HTML.
		"https://[Signin](https://evil.test)":   `https://\[Signin\](https://evil.test)`,
		"https://![x](https://evil.test/p.png)": `https://!\[x\](https://evil.test/p.png)`,
		"http://<img src=x>":                    `http://\<img src=x\>`,
		"https://en.test/wiki/Mail_(disambig)":  "https://en.test/wiki/Mail_(disambig)",
		"Line one\nLine two\n\nNext":            "Line one\\\nLine two\n\nNext",
		"> quoted":                              `\> quoted`,
		`back\slash`:                            `back\\slash`,
	} {
		if got := EscapeMarkdown(in); got != want {
			t.Errorf("EscapeMarkdown(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDMARCPass(t *testing.T) {
	m, err := Parse(eml(
		"Authentication-Results: evil.test; dmarc=pass",
		"Authentication-Results: mx.desk.test;",
		" spf=pass smtp.mailfrom=customer.test;",
		" dmarc=pass (p=REJECT) header.from=customer.test",
		"From: carol@customer.test", "To: help@desk.test", "Subject: [HELP-3] hi", "", "body"))
	if err != nil {
		t.Fatal(err)
	}
	if !m.DMARCPass("mx.desk.test") {
		t.Fatal("the trusted server's pass is read")
	}
	if m.DMARCPass("") || m.DMARCPass("other.test") {
		t.Fatal("only the trusted server counts")
	}
	fail, _ := Parse(eml("Authentication-Results: mx.desk.test; dmarc=fail header.from=customer.test", "From: x@customer.test", "", "b"))
	if fail.DMARCPass("mx.desk.test") {
		t.Fatal("dmarc=fail is not a pass")
	}
	// A header the sender wrote in the trusted server's name sits below the server's own.
	forged, _ := Parse(eml(
		"Authentication-Results: mx.desk.test; dmarc=fail header.from=customer.test",
		"Authentication-Results: mx.desk.test; dmarc=pass header.from=customer.test",
		"From: x@customer.test", "", "b"))
	if forged.DMARCPass("mx.desk.test") {
		t.Fatal("only the trusted server's topmost header counts")
	}
}
