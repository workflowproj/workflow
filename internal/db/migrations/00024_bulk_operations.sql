-- +goose Up
-- Bulk changes: one edit, transition or delete applied to many issues by a background job, one
-- issue at a time, as the person who asked. The issues are fixed when the change is created;
-- the job resumes from cursor (issues handled) after a restart, and a job carrying an older
-- seq stops, so only one execution works on an operation at a time.
CREATE TABLE bulk_operations (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_id         uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    action           text NOT NULL CHECK (action IN ('edit', 'transition', 'delete')),
    -- What to change: the edit's fields, or the transition's target status and comment.
    params           jsonb NOT NULL DEFAULT '{}',
    -- false: nobody is notified (no notifications, emails or chat messages).
    notify           boolean NOT NULL DEFAULT true,
    -- The query the issues were chosen with, when they were (shown with the operation).
    jql              text,
    issue_ids        uuid[] NOT NULL,
    total            integer NOT NULL,
    cursor           integer NOT NULL DEFAULT 0,
    succeeded        integer NOT NULL DEFAULT 0,
    skipped          integer NOT NULL DEFAULT 0,
    -- Issues left as they were, and why: [{"key", "code", "message"}].
    problems         jsonb NOT NULL DEFAULT '[]',
    status           text NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'cancelled', 'failed')),
    error            text,
    seq              integer NOT NULL DEFAULT 0,
    -- Times a stalled run was started again; the operation fails after a few.
    rescues          integer NOT NULL DEFAULT 0,
    cancel_requested boolean NOT NULL DEFAULT false,
    heartbeat_at     timestamptz NOT NULL DEFAULT now(),
    created_at       timestamptz NOT NULL DEFAULT now(),
    finished_at      timestamptz
);
CREATE INDEX bulk_operations_actor_idx ON bulk_operations (actor_id, created_at DESC);
-- One running operation per person.
CREATE UNIQUE INDEX bulk_operations_running_idx ON bulk_operations (actor_id) WHERE status = 'running';
CREATE INDEX bulk_operations_stalled_idx ON bulk_operations (heartbeat_at) WHERE status = 'running';

-- +goose Down
DROP TABLE bulk_operations;
