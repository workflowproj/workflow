package httpapi

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"

	"github.com/workflowproj/workflow/internal/apperr"
)

// receiveEmail takes one email from a mail service, in the form the service sends it:
//
//   - the raw message as the body (message/rfc822, application/octet-stream or text/plain),
//     from a Cloudflare Email Worker, a Postfix pipe or anything else that can POST;
//   - multipart form data with the raw message in "email" (SendGrid Inbound Parse, "POST the
//     raw, full MIME message") or "body-mime" (Mailgun, a route to a URL ending in "mime");
//   - JSON with the raw message in "RawEmail" (Postmark, "Include raw email content").
//
// The token (WFM_INBOUND_EMAIL_TOKEN) is a bearer token or the password of basic
// authentication, which is all some services can send. The recipient the service delivered to
// can be given in X-Envelope-To or ?to=; otherwise it is read from the message.
func (s *Server) receiveEmail(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.InboundEmail
	if !cfg.Configured() {
		http.NotFound(w, r)
		return
	}
	if !inboundTokenOK(r, cfg.Token) {
		w.Header().Set("WWW-Authenticate", `Basic realm="workflow-email"`)
		WriteProblem(s.Log, w, r, apperr.Unauthorized())
		return
	}
	// Forms and JSON wrap the message, JSON escaping it: allow for that, then check the message.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2*cfg.MaxBytes+1<<20))
	if err != nil {
		WriteProblem(s.Log, w, r, tooLarge(cfg.MaxBytes))
		return
	}
	raw, envelope, err := emailFromRequest(r, body)
	if err != nil {
		WriteProblem(s.Log, w, r, err)
		return
	}
	if int64(len(raw)) > cfg.MaxBytes {
		WriteProblem(s.Log, w, r, tooLarge(cfg.MaxBytes))
		return
	}
	if to := firstNonEmpty(r.Header.Get("X-Envelope-To"), r.URL.Query().Get("to")); to != "" {
		envelope = to
	}
	stored, err := s.ServiceDesk.ReceiveEmail(r.Context(), raw, "webhook", envelope)
	if err != nil {
		WriteProblem(s.Log, w, r, err)
		return
	}
	result := "accepted"
	if !stored {
		result = "duplicate"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"result": result})
}

func tooLarge(limit int64) error {
	return apperr.TooLarge("emails can be at most %d MB", limit>>20)
}

func inboundTokenOK(r *http.Request, token string) bool {
	given := ""
	if h := r.Header.Get("Authorization"); len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		given = strings.TrimSpace(h[7:])
	} else if _, password, ok := r.BasicAuth(); ok {
		given = password
	}
	return given != "" && subtle.ConstantTimeCompare([]byte(given), []byte(token)) == 1
}

// emailFromRequest finds the raw message in a request, and the recipient the service reports.
// The body has been read in full (and capped) already.
func emailFromRequest(r *http.Request, body []byte) (raw []byte, envelope string, err error) {
	ctype, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch ctype {
	case "multipart/form-data", "application/x-www-form-urlencoded":
		form, err := formFields(ctype, params["boundary"], body)
		if err != nil {
			return nil, "", err
		}
		for _, field := range []string{"email", "body-mime"} {
			if v := form[field]; v != "" {
				raw = []byte(v)
				break
			}
		}
		if raw == nil {
			return nil, "", apperr.BadRequest(`no message in the form: send the raw message in "email" or "body-mime"`)
		}
		envelope = form["recipient"] // Mailgun
		var sg struct {
			To []string `json:"to"`
		}
		if v := form["envelope"]; v != "" && json.Unmarshal([]byte(v), &sg) == nil && len(sg.To) > 0 {
			envelope = sg.To[0] // SendGrid
		}
		return raw, envelope, nil
	case "application/json":
		var pm struct {
			RawEmail          string
			OriginalRecipient string
		}
		if err := json.Unmarshal(body, &pm); err != nil {
			return nil, "", apperr.BadRequest("the JSON could not be read")
		}
		if pm.RawEmail == "" {
			return nil, "", apperr.BadRequest(`no message in the JSON: send the raw message in "RawEmail"`)
		}
		return []byte(pm.RawEmail), pm.OriginalRecipient, nil
	case "", "message/rfc822", "application/octet-stream", "text/plain":
		if len(body) == 0 {
			return nil, "", apperr.BadRequest("no message: the body is empty")
		}
		return body, "", nil
	}
	return nil, "", apperr.New(http.StatusUnsupportedMediaType, "unsupported_media_type",
		"send the raw message (message/rfc822), a form or JSON, not %s", ctype)
}

// formFields reads a form's fields from a body already in memory, files included (a file's
// content is its value): the first value of each name. Reading the parts here, rather than
// with Request.ParseMultipartForm, keeps them in the buffer that was capped and spills nothing
// to disk.
func formFields(ctype, boundary string, body []byte) (map[string]string, error) {
	unreadable := apperr.BadRequest("the form could not be read")
	fields := map[string]string{}
	if ctype == "application/x-www-form-urlencoded" {
		values, err := url.ParseQuery(string(body))
		if err != nil {
			return nil, unreadable
		}
		for k, v := range values {
			fields[k] = v[0]
		}
		return fields, nil
	}
	if boundary == "" {
		return nil, apperr.BadRequest("the form has no boundary")
	}
	mr := multipart.NewReader(bytes.NewReader(body), boundary)
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return fields, nil
		}
		if err != nil {
			return nil, unreadable
		}
		name := part.FormName()
		if _, seen := fields[name]; name == "" || seen {
			continue
		}
		v, err := io.ReadAll(part)
		if err != nil {
			return nil, unreadable
		}
		fields[name] = string(v)
	}
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
