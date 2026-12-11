// Package slackapp is Workflow's Slack app: a workspace is connected once ("Add to Slack"),
// and its bot then posts to channels, opens the Create issue form, previews issue links and
// sends notifications as direct messages.
//
// Slack reaches Workflow on the internet-facing hooks endpoints, which make no outbound calls:
// they verify the request, write to the database and queue jobs. Every call to Slack's API is
// made by a worker, or by the web component for the install and the channel list.
package slackapp

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/workflowproj/workflow/internal/automation"
	"github.com/workflowproj/workflow/internal/config"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/jobs"
	"github.com/workflowproj/workflow/internal/netguard"
	"github.com/workflowproj/workflow/internal/secure"
	"github.com/workflowproj/workflow/internal/slackapi"
	"github.com/workflowproj/workflow/internal/tracker"
)

type Service struct {
	Pool       *pgxpool.Pool
	Q          *dbq.Queries
	Tracker    *tracker.Service
	Automation *automation.Service
	Jobs       jobs.Enqueuer
	Box        *secure.Box
	Cfg        *config.Config
	Log        *slog.Logger
	API        *slackapi.Client
	Now        func() time.Time

	mu       sync.Mutex
	channels map[uuid.UUID]channelList
}

func New(pool *pgxpool.Pool, tr *tracker.Service, auto *automation.Service, enq jobs.Enqueuer, box *secure.Box, cfg *config.Config, log *slog.Logger) *Service {
	return &Service{
		Pool: pool, Q: dbq.New(pool), Tracker: tr, Automation: auto, Jobs: enq, Box: box, Cfg: cfg, Log: log, Now: time.Now,
		API:      &slackapi.Client{HTTP: netguard.Client(10*time.Second, cfg.WebhookAllowPrivate, cfg.OutboundAllowedHosts...), BaseURL: cfg.SlackAPIURL},
		channels: map[uuid.UUID]channelList{},
	}
}

// Via is recorded with changes people make from Slack ("Ada via Slack").
const Via = "Slack"

// token opens a connected workspace's bot token.
func (s *Service) token(ws dbq.SlackWorkspace) (string, bool) {
	if ws.RevokedAt != nil || ws.BotTokenEnc == "" {
		return "", false
	}
	raw, err := s.Box.Open(ws.BotTokenEnc)
	if err != nil {
		s.Log.Warn("open slack bot token", "team", ws.TeamID, "error", err)
		return "", false
	}
	return string(raw), true
}

// revokeIfGone marks a workspace disconnected when Slack no longer accepts its token.
func (s *Service) revokeIfGone(ctx context.Context, ws dbq.SlackWorkspace, err error) {
	if !slackapi.Revoked(err) {
		return
	}
	if rerr := s.Q.RevokeSlackWorkspace(ctx, ws.ID); rerr != nil {
		s.Log.Warn("mark slack workspace revoked", "error", rerr)
	}
}

func (s *Service) issueURL(key string) string { return s.Cfg.PublicURL + "/browse/" + key }
