-- Bulk changes (see the bulk package).

-- name: CreateBulkOperation :one
INSERT INTO bulk_operations (actor_id, action, params, notify, jql, issue_ids, total)
VALUES (@actor_id, @action, @params, @notify, sqlc.narg(jql), @issue_ids::uuid[], @total)
RETURNING *;

-- name: GetBulkOperation :one
SELECT * FROM bulk_operations WHERE id = $1;

-- name: ListBulkOperations :many
SELECT * FROM bulk_operations WHERE actor_id = $1 ORDER BY created_at DESC LIMIT 10;

-- name: SaveBulkProgress :one
-- Checkpoints a run after an issue, adding its problem (a one-element array, or empty); no row
-- when another execution has taken over.
UPDATE bulk_operations SET cursor = @cursor, succeeded = @succeeded, skipped = @skipped, problems = problems || @problem::jsonb, heartbeat_at = now()
WHERE id = @id AND seq = @seq AND status = 'running'
RETURNING cancel_requested;

-- name: FinishBulkOperation :exec
UPDATE bulk_operations SET status = @status, error = sqlc.narg(error), finished_at = now(), heartbeat_at = now()
WHERE id = @id AND seq = @seq AND status = 'running';

-- name: NextBulkSeq :one
-- Hands the operation to a new execution (a continuation or a rescue); the old one stops.
UPDATE bulk_operations SET seq = seq + 1, rescues = rescues + @rescue::int, heartbeat_at = now()
WHERE id = @id AND seq = @seq AND status = 'running'
RETURNING seq;

-- name: StalledBulkOperations :many
SELECT * FROM bulk_operations WHERE status = 'running' AND heartbeat_at < @before ORDER BY heartbeat_at LIMIT 20;

-- name: RequestBulkCancel :one
UPDATE bulk_operations SET cancel_requested = true WHERE id = $1 AND status = 'running' RETURNING *;

-- name: PruneBulkOperations :execrows
DELETE FROM bulk_operations WHERE status <> 'running' AND created_at < @before;
