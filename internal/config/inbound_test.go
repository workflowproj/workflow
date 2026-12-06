package config

import (
	"strings"
	"testing"
	"time"
)

func TestInboundEmailConfig(t *testing.T) {
	base := func(extra map[string]string) map[string]string {
		vars := map[string]string{"WFM_DATABASE_URL": "postgres://wfm@db/wfm"}
		for k, v := range extra {
			vars[k] = v
		}
		return vars
	}
	c, err := load(t, base(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.InboundEmail.Configured() || c.InboundEmail.Webhook() {
		t.Fatal("off by default")
	}

	c, err = load(t, base(map[string]string{
		"WFM_INBOUND_IMAP_HOST": "imap.example.com", "WFM_INBOUND_IMAP_USERNAME": "help@example.com", "WFM_INBOUND_IMAP_PASSWORD": "app-password",
	}))
	if err != nil {
		t.Fatal(err)
	}
	m := c.InboundEmail.IMAP
	if !c.InboundEmail.Configured() || c.InboundEmail.Webhook() || m.Port != 993 || m.TLS != "tls" || m.Folder != "INBOX" ||
		m.ProcessedFolder != "Workflow/Processed" || m.MarkRead || m.PollInterval != time.Minute {
		t.Fatalf("defaults: %+v", m)
	}
	c, err = load(t, base(map[string]string{
		"WFM_INBOUND_IMAP_HOST": "imap.example.com", "WFM_INBOUND_IMAP_USERNAME": "u", "WFM_INBOUND_IMAP_PASSWORD": "p", "WFM_INBOUND_IMAP_TLS": "starttls",
	}))
	if err != nil || c.InboundEmail.IMAP.Port != 143 {
		t.Fatalf("STARTTLS uses port 143: %v %v", c.InboundEmail.IMAP.Port, err)
	}

	for want, vars := range map[string]map[string]string{
		"WFM_INBOUND_EMAIL_TOKEN":           {"WFM_INBOUND_EMAIL_TOKEN": "short"},
		"WFM_INBOUND_EMAIL_MAX_MB":          {"WFM_INBOUND_EMAIL_MAX_MB": "500"},
		"WFM_INBOUND_IMAP_USERNAME":         {"WFM_INBOUND_IMAP_HOST": "imap.example.com"},
		"WFM_INBOUND_IMAP_TLS":              {"WFM_INBOUND_IMAP_HOST": "h", "WFM_INBOUND_IMAP_USERNAME": "u", "WFM_INBOUND_IMAP_PASSWORD": "p", "WFM_INBOUND_IMAP_TLS": "ssl"},
		"WFM_INBOUND_IMAP_PROCESSED_FOLDER": {"WFM_INBOUND_IMAP_HOST": "h", "WFM_INBOUND_IMAP_USERNAME": "u", "WFM_INBOUND_IMAP_PASSWORD": "p", "WFM_INBOUND_IMAP_PROCESSED_FOLDER": "inbox"},
		"WFM_INBOUND_IMAP_POLL_INTERVAL":    {"WFM_INBOUND_IMAP_HOST": "h", "WFM_INBOUND_IMAP_USERNAME": "u", "WFM_INBOUND_IMAP_PASSWORD": "p", "WFM_INBOUND_IMAP_POLL_INTERVAL": "1s"},
	} {
		if _, err := load(t, base(vars)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	// Marking read keeps messages in the folder, so no processed folder is needed.
	if _, err := load(t, base(map[string]string{"WFM_INBOUND_IMAP_HOST": "h", "WFM_INBOUND_IMAP_USERNAME": "u", "WFM_INBOUND_IMAP_PASSWORD": "p", "WFM_INBOUND_IMAP_MARK_READ": "true", "WFM_INBOUND_IMAP_PROCESSED_FOLDER": ""})); err != nil {
		t.Fatal(err)
	}
}
