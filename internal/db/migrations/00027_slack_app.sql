-- +goose Up
-- Slack workspaces where the Slack app is installed ("Add to Slack"). The bot token posts to
-- channels, opens forms, previews links and sends direct messages.
CREATE TABLE slack_workspaces (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id       text NOT NULL UNIQUE,
    team_name     text NOT NULL,
    team_domain   text NOT NULL DEFAULT '',
    app_id        text NOT NULL DEFAULT '',
    bot_user_id   text NOT NULL DEFAULT '',
    bot_token_enc text NOT NULL,             -- sealed; '' once disconnected
    scopes        text NOT NULL DEFAULT '',
    installed_by  uuid REFERENCES users (id) ON DELETE SET NULL,
    installed_at  timestamptz NOT NULL DEFAULT now(),
    -- Set when an admin disconnects the workspace or Slack reports the app removed.
    revoked_at    timestamptz
);

-- Who a Slack member is here, matched by email address. user_id is NULL when nobody matches
-- and slack_user_id is '' when a person has no Slack account; both are checked again later.
CREATE TABLE slack_users (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    workspace_id  uuid NOT NULL REFERENCES slack_workspaces (id) ON DELETE CASCADE,
    slack_user_id text NOT NULL DEFAULT '',
    user_id       uuid REFERENCES users (id) ON DELETE CASCADE,
    checked_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX slack_users_member_idx ON slack_users (workspace_id, slack_user_id) WHERE slack_user_id <> '';
CREATE UNIQUE INDEX slack_users_person_idx ON slack_users (workspace_id, user_id) WHERE user_id IS NOT NULL;

-- A chat channel is reached through an incoming webhook, or by the Slack app's bot.
ALTER TABLE chat_channels
    ADD COLUMN slack_workspace_id uuid REFERENCES slack_workspaces (id) ON DELETE CASCADE,
    ADD COLUMN slack_channel_id text NOT NULL DEFAULT '',
    ADD CONSTRAINT chat_channels_target_check CHECK (
        (slack_workspace_id IS NULL AND slack_channel_id = '' AND webhook_url_enc <> '')
        OR (slack_workspace_id IS NOT NULL AND slack_channel_id <> '' AND webhook_url_enc = '' AND provider = 'slack'));

-- Which kinds of notification a person also gets as a direct message in Slack, e.g.
-- {"commented": true}. Kinds not listed use their default (internal/slackapp).
CREATE TABLE slack_notification_settings (
    user_id    uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    kinds      jsonb NOT NULL DEFAULT '{}',
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE slack_notification_settings;
ALTER TABLE chat_channels DROP CONSTRAINT chat_channels_target_check, DROP COLUMN slack_channel_id, DROP COLUMN slack_workspace_id;
DROP TABLE slack_users, slack_workspaces;
