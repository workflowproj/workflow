// Package inbound reads email sent to a service desk: the addresses and ids that route and
// thread it, the new text of a reply without the quoted message under it, attachments, and the
// signs of mail sent by a machine (auto-replies, bounces, lists), which the desk must not answer.
// It knows nothing about desks or requests.
package inbound

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/jhillyerd/enmime/v2"
)

// Address is one mailbox: a display name and a lower-cased address.
type Address struct {
	Name  string
	Email string
}

// Attachment is a file sent with a message (attached, or inline like a pasted screenshot).
type Attachment struct {
	Filename    string
	ContentType string
	Data        []byte
}

// Message is a parsed email.
type Message struct {
	// MessageID is the Message-ID without angle brackets; a message without one gets an id
	// made from its content, so the same message is recognised when it arrives twice.
	MessageID  string
	InReplyTo  []string
	References []string
	From       Address
	To, Cc     []Address
	// DeliveredTo and OriginalTo come from Delivered-To and X-Original-To, set by mail servers
	// that forward to the desk.
	DeliveredTo []string
	OriginalTo  []string
	Subject     string
	Date        time.Time
	// Text is the body as plain text (converted from HTML when the message has no text part).
	Text        string
	Attachments []Attachment
	header      func(string) string
	headers     func(string) []string
	contentType string
	returnPath  string
	hasReturn   bool
}

// Header returns a header's value (decoded).
func (m *Message) Header(name string) string { return m.header(name) }

// HeaderValues returns every value of a header (decoded).
func (m *Message) HeaderValues(name string) []string { return m.headers(name) }

// maxParts bounds the work a hostile message can cause.
const maxParts = 200

// Parse reads a raw RFC 5322 message.
func Parse(raw []byte) (*Message, error) {
	env, err := enmime.NewParser(enmime.MaxMIMEParts(maxParts), enmime.SkipMalformedParts(true)).ReadEnvelope(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("reading the message: %w", err)
	}
	m := &Message{header: env.GetHeader, headers: env.GetHeaderValues, Subject: strings.TrimSpace(env.GetHeader("Subject"))}
	m.MessageID = firstID(env.GetHeader("Message-ID"))
	if m.MessageID == "" {
		sum := sha256.Sum256(raw)
		m.MessageID = "sha256-" + hex.EncodeToString(sum[:16]) + "@inbound.invalid"
	}
	m.InReplyTo = ids(env.GetHeader("In-Reply-To"))
	m.References = ids(env.GetHeader("References"))
	if from := addresses(env, "From"); len(from) > 0 {
		m.From = from[0]
	}
	m.To, m.Cc = addresses(env, "To"), addresses(env, "Cc")
	for _, v := range env.GetHeaderValues("Delivered-To") {
		m.DeliveredTo = append(m.DeliveredTo, bare(v))
	}
	for _, v := range env.GetHeaderValues("X-Original-To") {
		m.OriginalTo = append(m.OriginalTo, bare(v))
	}
	if d, err := mail.ParseDate(env.GetHeader("Date")); err == nil {
		m.Date = d
	}
	if rp := env.GetHeaderValues("Return-Path"); len(rp) > 0 {
		m.hasReturn, m.returnPath = true, strings.TrimSpace(rp[0])
	}
	if env.Root != nil {
		m.contentType = strings.ToLower(env.Root.ContentType)
	}
	m.Text = normalise(env.Text)
	for _, p := range append(append([]*enmime.Part{}, env.Attachments...), env.Inlines...) {
		if len(p.Content) == 0 {
			continue
		}
		name := strings.TrimSpace(p.FileName)
		if name == "" {
			name = "attachment"
		}
		m.Attachments = append(m.Attachments, Attachment{Filename: name, ContentType: p.ContentType, Data: p.Content})
	}
	return m, nil
}

// Recipients lists the addresses the message was sent to, most reliable first: the envelope
// recipient (from the delivering service), Delivered-To, X-Original-To, To, then Cc. Duplicates
// are left out.
func (m *Message) Recipients(envelope ...string) []string {
	var out []string
	add := func(a string) {
		a = bare(a)
		if a != "" && !contains(out, a) {
			out = append(out, a)
		}
	}
	for _, e := range envelope {
		for _, a := range strings.Split(e, ",") {
			add(a)
		}
	}
	for _, list := range [][]string{m.DeliveredTo, m.OriginalTo} {
		for _, a := range list {
			add(a)
		}
	}
	for _, list := range [][]Address{m.To, m.Cc} {
		for _, a := range list {
			add(a.Email)
		}
	}
	return out
}

// LoopHeader marks email the desk sends, so a copy that comes back is recognised.
const LoopHeader = "X-Workflow-Loop"

// Automated reports whether the message was sent by a machine rather than a person, and why:
// an auto-reply, a bounce, bulk mail, or one of the desk's own emails coming back. Answering
// those would start a loop of emails.
func (m *Message) Automated() (bool, string) {
	h := func(k string) string { return strings.ToLower(strings.TrimSpace(m.header(k))) }
	switch {
	case h(LoopHeader) != "":
		return true, "sent by Workflow"
	case h("Auto-Submitted") != "" && h("Auto-Submitted") != "no":
		return true, "Auto-Submitted: " + h("Auto-Submitted")
	case h("Precedence") == "bulk" || h("Precedence") == "junk" || h("Precedence") == "auto_reply":
		return true, "Precedence: " + h("Precedence")
	case h("X-Autoreply") != "" || h("X-Autorespond") != "" || h("X-Autoresponder") != "":
		return true, "an auto-reply"
	case strings.HasPrefix(m.contentType, "multipart/report"):
		return true, "a delivery report"
	case m.hasReturn && (m.returnPath == "<>" || m.returnPath == ""):
		return true, "no return address (a bounce or notification)"
	}
	local, _, _ := strings.Cut(m.From.Email, "@")
	switch local {
	case "mailer-daemon", "postmaster", "noreply", "no-reply", "donotreply", "do-not-reply":
		return true, "sent from " + m.From.Email
	}
	if m.From.Email == "" {
		return true, "no sender"
	}
	return false, ""
}

var subjectPrefix = regexp.MustCompile(`(?i)^\s*((re|fw|fwd|aw|wg|sv|vs|antw|réf|tr)\s*(\[\d+\])?\s*:\s*)+`)

// CleanSubject removes reply and forward prefixes ("Re:", "Fwd:", "AW:" and the like) and
// squeezes white space; an empty subject stays empty.
func CleanSubject(s string) string {
	for {
		t := subjectPrefix.ReplaceAllString(s, "")
		if t == s {
			break
		}
		s = t
	}
	return strings.Join(strings.Fields(s), " ")
}

// ReplyMarker is written at the top of the desk's emails; a reply's new text is above it.
const ReplyMarker = "##- Reply above this line -##"

var (
	// "On Tue, 1 Dec 2026 at 10:00, Ada <ada@example.com> wrote:", possibly wrapped over two lines.
	wroteLine = regexp.MustCompile(`(?m)^\s*(On|Le|Am|El|Il|Op|Den|W dniu)\b[^\n]*(\n[^\n]*)?\b(wrote|a écrit|schrieb|escribió|ha scritto|schreef|skrev|napisał)\s*:\s*$`)
	// Outlook's header block for the message replied to.
	outlookBlock = regexp.MustCompile(`(?m)^\s*(\*?From:\*?|De :|Von:|De:)[^\n]*\n\s*(\*?(Sent|Date):\*?|Envoyé :|Gesendet:|Enviado:)`)
	separators   = regexp.MustCompile(`(?m)^\s*(-{2,}\s*Original Message\s*-{2,}|-{2,}\s*Forwarded message\s*-{2,}|_{10,})\s*$`)
	sentFrom     = regexp.MustCompile(`(?mi)^\s*(Sent from my |Sent from Outlook|Get Outlook for )[^\n]*$`)
)

// StripQuoted returns the new text of a reply: the text above the desk's reply marker, an
// "On … wrote:" line, an Outlook header block or an "Original Message" separator, without a
// trailing quoted block, signature ("-- ") or "Sent from my phone" line. It may be empty when a
// reply only quotes.
func StripQuoted(text string) string {
	text = normalise(text)
	cut := len(text)
	if i := strings.Index(text, ReplyMarker); i >= 0 {
		cut = lineStart(text, i)
	}
	for _, re := range []*regexp.Regexp{wroteLine, outlookBlock, separators} {
		if loc := re.FindStringIndex(text[:cut]); loc != nil {
			cut = min(cut, lineStart(text, loc[0]))
		}
	}
	text = text[:cut]
	lines := strings.Split(text, "\n")
	// The signature: everything after a "-- " line.
	for n, l := range lines {
		if l == "-- " || l == "--" {
			lines = lines[:n]
			break
		}
	}
	// A trailing quoted block, and blank lines around it.
	for len(lines) > 0 {
		last := strings.TrimSpace(lines[len(lines)-1])
		if last == "" || strings.HasPrefix(last, ">") || sentFrom.MatchString(last) {
			lines = lines[:len(lines)-1]
			continue
		}
		break
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

var (
	listStart = regexp.MustCompile(`^(\s*)([#>+=-]|\d+[.)])`)
	inline    = strings.NewReplacer(`\`, `\\`, "`", "\\`", `*`, `\*`, `_`, `\_`, `[`, `\[`, `]`, `\]`, `<`, `\<`, `>`, `\>`, `~`, `\~`, `|`, `\|`)
)

// EscapeMarkdown makes plain text safe to show as Markdown: what it says is shown as written
// (no headings, links, emphasis or HTML), web addresses stay clickable, and its line breaks are
// kept.
func EscapeMarkdown(text string) string {
	lines := strings.Split(normalise(text), "\n")
	for n, l := range lines {
		words := strings.Split(l, " ")
		for w, word := range words {
			// A web address is left as written, unless it carries what could open a link, an image,
			// HTML or code ("https://[text](address)").
			if !(strings.HasPrefix(word, "http://") || strings.HasPrefix(word, "https://")) || strings.ContainsAny(word, "[]<>`\\") {
				words[w] = inline.Replace(word)
			}
		}
		l = strings.Join(words, " ")
		if m := listStart.FindStringSubmatchIndex(l); m != nil && !strings.HasPrefix(l[m[4]:], `\`) {
			// Escape the marker's last character: "\#", "\-", "1\.".
			at := m[5] - 1
			l = l[:at] + `\` + l[at:]
		}
		lines[n] = l
	}
	// A line break inside a paragraph is a hard break ("\" at the end of the line).
	var b strings.Builder
	for n, l := range lines {
		b.WriteString(l)
		if n < len(lines)-1 {
			if strings.TrimSpace(l) != "" && strings.TrimSpace(lines[n+1]) != "" {
				b.WriteString(`\`)
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// DMARCPass reports whether a trusted mail server (authservID, the first part of its
// Authentication-Results header) says the sender's domain passed DMARC. Other servers' headers,
// which a sender could have written, are ignored, and so is anything below the trusted server's
// topmost header: a server adds its header above those the message arrived with.
func (m *Message) DMARCPass(authservID string) bool {
	if authservID == "" {
		return false
	}
	for _, v := range m.headers("Authentication-Results") {
		id, rest, _ := strings.Cut(v, ";")
		if !strings.EqualFold(strings.TrimSpace(strings.Fields(id + " x")[0]), authservID) {
			continue
		}
		for _, part := range strings.Split(rest, ";") {
			if f := strings.Fields(strings.ToLower(part)); len(f) > 0 && f[0] == "dmarc=pass" {
				return true
			}
		}
		return false
	}
	return false
}

func normalise(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, " ", " ")
	lines := strings.Split(s, "\n")
	for n, l := range lines {
		if l != "-- " {
			lines[n] = strings.TrimRight(l, " \t")
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func lineStart(s string, i int) int {
	return strings.LastIndexByte(s[:i], '\n') + 1
}

func addresses(env *enmime.Envelope, key string) []Address {
	list, err := env.AddressList(key)
	if err != nil {
		return nil
	}
	out := make([]Address, 0, len(list))
	for _, a := range list {
		out = append(out, Address{Name: strings.TrimSpace(a.Name), Email: strings.ToLower(strings.TrimSpace(a.Address))})
	}
	return out
}

// bare reduces "Name <a@b>" or "<a@b>" to a lower-cased "a@b".
func bare(s string) string {
	s = strings.TrimSpace(s)
	if a, err := mail.ParseAddress(s); err == nil {
		return strings.ToLower(a.Address)
	}
	return strings.ToLower(strings.Trim(s, "<> "))
}

var idPattern = regexp.MustCompile(`<([^<>\s]+)>`)

func ids(s string) []string {
	var out []string
	for _, m := range idPattern.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	if len(out) == 0 {
		for _, f := range strings.Fields(s) {
			out = append(out, strings.Trim(f, "<>"))
		}
	}
	return out
}

func firstID(s string) string {
	if l := ids(s); len(l) > 0 {
		return l[0]
	}
	return ""
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
