-- name: UpsertSlackWorkspace :one
INSERT INTO slack_workspaces (team_id, team_name, team_domain, app_id, bot_user_id, bot_token_enc, scopes, installed_by)
VALUES (@team_id, @team_name, @team_domain, @app_id, @bot_user_id, @bot_token_enc, @scopes, @installed_by)
ON CONFLICT (team_id) DO UPDATE SET team_name = EXCLUDED.team_name, team_domain = EXCLUDED.team_domain,
    app_id = EXCLUDED.app_id, bot_user_id = EXCLUDED.bot_user_id, bot_token_enc = EXCLUDED.bot_token_enc,
    scopes = EXCLUDED.scopes, installed_by = EXCLUDED.installed_by, installed_at = now(), revoked_at = NULL
RETURNING *;

-- name: GetSlackWorkspace :one
SELECT * FROM slack_workspaces WHERE id = $1;

-- name: GetSlackWorkspaceByTeam :one
SELECT * FROM slack_workspaces WHERE team_id = $1;

-- name: ListSlackWorkspaces :many
SELECT w.*, (SELECT count(*) FROM chat_channels c WHERE c.slack_workspace_id = w.id) AS channel_count
FROM slack_workspaces w ORDER BY w.team_name, w.installed_at;

-- name: ListConnectedSlackWorkspaces :many
SELECT * FROM slack_workspaces WHERE revoked_at IS NULL AND bot_token_enc <> '' ORDER BY installed_at;

-- name: RevokeSlackWorkspace :exec
UPDATE slack_workspaces SET bot_token_enc = '', revoked_at = now() WHERE id = $1;

-- name: DeleteSlackWorkspace :exec
DELETE FROM slack_workspaces WHERE id = $1;

-- name: SetSlackWorkspaceDomain :exec
UPDATE slack_workspaces SET team_domain = @team_domain WHERE id = @id AND team_domain <> @team_domain;

-- name: GetSlackMember :one
SELECT * FROM slack_users WHERE workspace_id = @workspace_id AND slack_user_id = @slack_user_id;

-- name: GetSlackPerson :one
SELECT * FROM slack_users WHERE workspace_id = @workspace_id AND user_id = @user_id;

-- name: DeleteSlackMember :exec
DELETE FROM slack_users WHERE workspace_id = @workspace_id
    AND ((@slack_user_id::text <> '' AND slack_user_id = @slack_user_id) OR user_id = sqlc.narg('user_id'));

-- name: CreateSlackMember :exec
INSERT INTO slack_users (workspace_id, slack_user_id, user_id) VALUES (@workspace_id, @slack_user_id, @user_id);

-- name: GetSlackNotificationKinds :one
SELECT kinds FROM slack_notification_settings WHERE user_id = $1;

-- name: SetSlackNotificationKinds :exec
INSERT INTO slack_notification_settings (user_id, kinds) VALUES (@user_id, @kinds)
ON CONFLICT (user_id) DO UPDATE SET kinds = EXCLUDED.kinds, updated_at = now();

-- name: RecentNotificationExists :one
SELECT EXISTS (
    SELECT 1 FROM notifications
    WHERE user_id = @user_id AND issue_id = @issue_id AND kind = @kind AND title = @title
      AND created_at > now() - interval '1 day'
);
