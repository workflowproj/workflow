package slackapp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/notify"
)

// ---------------------------------------------------------------------------
// Direct messages: which kinds of notification a person also gets in Slack

// dmDefault are the kinds sent as direct messages unless a person turns them off: the ones
// that are about them personally. The others are there to turn on.
var dmDefault = []string{"assigned", "mentioned", "sla", "licences"}

// DMKinds are the kinds of notification that can be sent as direct messages, in display
// order: every kind except the customer portal's.
func DMKinds() []notify.Kind {
	var out []notify.Kind
	for _, k := range notify.Kinds {
		if !k.Portal {
			out = append(out, k)
		}
	}
	return out
}

// DMDefault reports whether a kind is sent as a direct message by default.
func DMDefault(kind string) bool { return slices.Contains(dmDefault, kind) }

func kindLabel(kind string) string {
	if k, ok := notify.KindByKey(kind); ok {
		return k.Label
	}
	return "Notification"
}

// Kinds says, for every kind, whether a person gets it as a direct message.
func (s *Service) Kinds(ctx context.Context, userID uuid.UUID) (map[string]bool, error) {
	chosen := map[string]bool{}
	raw, err := s.Q.GetSlackNotificationKinds(ctx, userID)
	if err == nil {
		_ = json.Unmarshal(raw, &chosen)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	out := map[string]bool{}
	for _, k := range DMKinds() {
		if v, ok := chosen[k.Key]; ok {
			out[k.Key] = v
		} else {
			out[k.Key] = DMDefault(k.Key)
		}
	}
	return out, nil
}

// SetKinds changes some of a person's choices; kinds not named stay as they are.
func (s *Service) SetKinds(ctx context.Context, userID uuid.UUID, change map[string]bool) (map[string]bool, error) {
	cur, err := s.Kinds(ctx, userID)
	if err != nil {
		return nil, err
	}
	for kind, on := range change {
		if _, ok := cur[kind]; !ok {
			return nil, apperr.Invalid("kinds", "unknown notification kind %q", kind)
		}
		cur[kind] = on
	}
	raw, err := json.Marshal(cur)
	if err != nil {
		return nil, err
	}
	return cur, s.Q.SetSlackNotificationKinds(ctx, dbq.SetSlackNotificationKindsParams{UserID: userID, Kinds: raw})
}

// ---------------------------------------------------------------------------
// Channels to choose from

// ChannelChoice is a Slack channel a project can post to.
type ChannelChoice struct {
	WorkspaceID   uuid.UUID
	WorkspaceName string
	ID            string
	Name          string
	Private       bool
}

type channelList struct {
	at   time.Time
	list []ChannelChoice
}

const (
	channelsFresh = time.Minute
	// maxChannels bounds how many channels of a workspace are read and remembered.
	maxChannels = 20000
	// maxChoices bounds one answer.
	maxChoices = 50
)

func (s *Service) workspaceChannels(ctx context.Context, ws dbq.SlackWorkspace) ([]ChannelChoice, error) {
	s.mu.Lock()
	cached, ok := s.channels[ws.ID]
	s.mu.Unlock()
	if ok && s.Now().Sub(cached.at) < channelsFresh {
		return cached.list, nil
	}
	token, ok := s.token(ws)
	if !ok {
		return nil, nil
	}
	chans, err := s.API.Channels(ctx, token, maxChannels)
	if err != nil {
		s.revokeIfGone(ctx, ws, err)
		return nil, err
	}
	list := make([]ChannelChoice, 0, len(chans))
	for _, c := range chans {
		list = append(list, ChannelChoice{WorkspaceID: ws.ID, WorkspaceName: ws.TeamName, ID: c.ID, Name: c.Name, Private: c.Private})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	s.mu.Lock()
	s.channels[ws.ID] = channelList{at: s.Now(), list: list}
	s.mu.Unlock()
	return list, nil
}

// Channels lists the channels of the connected workspaces whose name contains query: public
// ones, and the private ones the app was invited to. Names that start with the query come first.
func (s *Service) Channels(ctx context.Context, query string) ([]ChannelChoice, error) {
	workspaces, err := s.Q.ListConnectedSlackWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	query = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(query), "#"))
	var starts, contains []ChannelChoice
	var failed error
	for _, ws := range workspaces {
		list, err := s.workspaceChannels(ctx, ws)
		if err != nil {
			failed = err
			continue
		}
		for _, c := range list {
			switch name := strings.ToLower(c.Name); {
			case strings.HasPrefix(name, query):
				starts = append(starts, c)
			case strings.Contains(name, query):
				contains = append(contains, c)
			}
		}
	}
	out := append(starts, contains...)
	if len(out) == 0 && failed != nil {
		return nil, apperr.New(502, "slack_unavailable", "Slack did not list the channels (%s)", describe(failed))
	}
	if len(out) > maxChoices {
		out = out[:maxChoices]
	}
	return out, nil
}
