package notify

import (
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// replyPrefix starts the payload of a service desk email's Message-ID.
const replyPrefix = "r1"

// ReplyMessageID is the Message-ID of a service desk email to one person about one request:
// signed (WFM_SECRET_KEY), so a reply quoting it in In-Reply-To or References is matched to the
// request it answers without trusting anything else in the email. Each email gets a new one.
func (s *Service) ReplyMessageID(issueID, userID uuid.UUID) string {
	nonce := make([]byte, 6)
	_, _ = rand.Read(nonce)
	payload := replyPrefix + hex.EncodeToString(issueID[:]) + hex.EncodeToString(userID[:]) + hex.EncodeToString(nonce)
	return "<" + s.Box.Sign(payload) + "@" + s.host() + ">"
}

// VerifyReplyID reads a Message-ID (without angle brackets) made by ReplyMessageID: the request
// and the person the email went to.
func (s *Service) VerifyReplyID(id string) (issueID, userID uuid.UUID, ok bool) {
	local, _, _ := strings.Cut(strings.Trim(id, "<> "), "@")
	payload, ok := s.Box.Verify(local)
	if !ok || !strings.HasPrefix(payload, replyPrefix) {
		return uuid.Nil, uuid.Nil, false
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(payload, replyPrefix))
	if err != nil || len(raw) != 38 {
		return uuid.Nil, uuid.Nil, false
	}
	copy(issueID[:], raw[:16])
	copy(userID[:], raw[16:32])
	return issueID, userID, true
}

// ThreadIssue reads the thread reference every email about an issue carries
// ("issue.<id>@<our host>"), returning the issue.
func (s *Service) ThreadIssue(id string) (uuid.UUID, bool) {
	local, host, ok := strings.Cut(strings.Trim(id, "<> "), "@")
	if !ok || !strings.EqualFold(host, s.host()) || !strings.HasPrefix(local, "issue.") {
		return uuid.Nil, false
	}
	issueID, err := uuid.Parse(strings.TrimPrefix(local, "issue."))
	return issueID, err == nil
}

func (s *Service) host() string {
	if u, err := url.Parse(s.Cfg.PublicURL); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "wfm"
}
