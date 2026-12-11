package slackapp

import (
	"encoding/json"
	"strings"

	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/jobs"
	"github.com/workflowproj/workflow/internal/tracker"
)

// The Create issue form is one or two Slack modals: choose a project (skipped when it is
// known or there is only one), then describe the issue. Submitting the first swaps it for the
// second in the answer to Slack, so no call to Slack is needed.
const (
	viewPickProject = "wfm_pick_project"
	viewCreate      = "wfm_create"

	blockProject     = "project"
	blockType        = "type"
	blockSummary     = "summary"
	blockDescription = "description"
	blockPriority    = "priority"
	actionValue      = "v"
)

// Slack's limits.
const (
	maxOptions     = 100
	maxOptionText  = 75
	maxMetadata    = 3000
	maxDescription = 3000
)

// formMeta travels with the form in the modal's private metadata.
type formMeta struct {
	Project string             `json:"p,omitempty"`
	Message *jobs.SlackMessage `json:"m,omitempty"`
}

func (m formMeta) encode() string {
	raw, _ := json.Marshal(m)
	if len(raw) > maxMetadata && m.Message != nil {
		// Too long for Slack: keep the link to the message and drop its text.
		short := *m.Message
		short.Text = ""
		m.Message = &short
		raw, _ = json.Marshal(m)
	}
	return string(raw)
}

func decodeMeta(s string) formMeta {
	var m formMeta
	_ = json.Unmarshal([]byte(s), &m)
	return m
}

func plainText(s string) map[string]any {
	return map[string]any{"type": "plain_text", "text": s, "emoji": true}
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func option(text, value string) map[string]any {
	return map[string]any{"text": plainText(clip(text, maxOptionText)), "value": value}
}

func modal(callbackID, submit string, meta formMeta, blocks []any) map[string]any {
	return map[string]any{
		"type": "modal", "callback_id": callbackID, "title": plainText("Create issue"),
		"submit": plainText(submit), "close": plainText("Cancel"),
		"private_metadata": meta.encode(), "blocks": blocks,
	}
}

func selectBlock(blockID, label string, options []any, initial map[string]any) map[string]any {
	el := map[string]any{"type": "static_select", "action_id": actionValue, "options": options}
	if initial != nil {
		el["initial_option"] = initial
	}
	return map[string]any{"type": "input", "block_id": blockID, "label": plainText(label), "element": el}
}

// pickProjectView asks which project the issue goes in.
func pickProjectView(projects []dbq.Project, meta formMeta) map[string]any {
	var options []any
	for _, p := range projects {
		if len(options) == maxOptions {
			break
		}
		options = append(options, option(p.Key+" · "+p.Name, p.Key))
	}
	return modal(viewPickProject, "Next", meta, []any{selectBlock(blockProject, "Project", options, nil)})
}

// creatableTypes are the issue types the form offers: work that needs no parent. Sub-tasks
// need a parent issue, and risks and decisions have fields of their own.
func creatableTypes(types []dbq.ListIssueTypesRow) []dbq.ListIssueTypesRow {
	var out []dbq.ListIssueTypesRow
	for _, t := range types {
		if t.Kind == tracker.KindWork && t.Level >= 0 {
			out = append(out, t)
		}
	}
	return out
}

var priorities = [][2]string{{"highest", "Highest"}, {"high", "High"}, {"medium", "Medium"}, {"low", "Low"}, {"lowest", "Lowest"}}

// messageDescription starts the description from the Slack message the form was opened on.
func messageDescription(m *jobs.SlackMessage) string {
	if m == nil {
		return ""
	}
	var b strings.Builder
	if text := strings.TrimSpace(m.Text); text != "" {
		b.WriteString("> " + strings.ReplaceAll(text, "\n", "\n> "))
	}
	if m.Link != "" {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("[From a message in Slack](" + m.Link + ")")
	}
	return clip(b.String(), maxDescription)
}

// createView is the form itself, for one project.
func createView(p dbq.Project, types []dbq.ListIssueTypesRow, meta formMeta) map[string]any {
	meta.Project = p.Key
	var typeOptions []any
	var first, task map[string]any
	for _, t := range types {
		if len(typeOptions) == maxOptions {
			break
		}
		o := option(t.Name, t.Key)
		typeOptions = append(typeOptions, o)
		if first == nil {
			first = o
		}
		if t.Key == "task" {
			task = o
		}
	}
	if task != nil {
		first = task
	}
	var priorityOptions []any
	var medium map[string]any
	for _, pr := range priorities {
		o := option(pr[1], pr[0])
		priorityOptions = append(priorityOptions, o)
		if pr[0] == "medium" {
			medium = o
		}
	}
	description := map[string]any{"type": "plain_text_input", "action_id": actionValue, "multiline": true, "max_length": maxDescription}
	if d := messageDescription(meta.Message); d != "" {
		description["initial_value"] = d
	}
	return modal(viewCreate, "Create", meta, []any{
		map[string]any{"type": "context", "elements": []any{map[string]any{"type": "mrkdwn", "text": "Project *" + escape(p.Key+" · "+p.Name) + "*"}}},
		selectBlock(blockType, "Type", typeOptions, first),
		map[string]any{"type": "input", "block_id": blockSummary, "label": plainText("Summary"),
			"element": map[string]any{"type": "plain_text_input", "action_id": actionValue, "max_length": 255}},
		map[string]any{"type": "input", "block_id": blockDescription, "optional": true, "label": plainText("Description"), "element": description},
		selectBlock(blockPriority, "Priority", priorityOptions, medium),
	})
}

// escape makes text safe inside Slack mrkdwn.
func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
