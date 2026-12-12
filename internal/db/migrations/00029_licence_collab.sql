-- +goose Up
-- Comments and files on a licence, and what its history is read from.
CREATE TABLE licence_comments (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    licence_id uuid NOT NULL REFERENCES licences (id) ON DELETE CASCADE,
    author_id  uuid REFERENCES users (id) ON DELETE SET NULL,
    body       text NOT NULL,
    edited_at  timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX licence_comments_licence_idx ON licence_comments (licence_id, created_at);

-- Contracts, quotes and invoices kept with a licence; the content is in the attachment store.
CREATE TABLE licence_attachments (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    licence_id   uuid NOT NULL REFERENCES licences (id) ON DELETE CASCADE,
    uploader_id  uuid REFERENCES users (id) ON DELETE SET NULL,
    filename     text NOT NULL,
    content_type text NOT NULL,
    size_bytes   bigint NOT NULL,
    object_key   text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX licence_attachments_licence_idx ON licence_attachments (licence_id, created_at);

-- A licence's history is its audit entries.
CREATE INDEX audit_events_target_idx ON audit_events (target_type, target_id, id);

-- Renewal reminders are now one of the kinds people choose a delivery for.
UPDATE notifications SET kind = 'licences' WHERE kind = 'licence_renewal';

-- +goose Down
UPDATE notifications SET kind = 'licence_renewal' WHERE kind = 'licences';
DROP INDEX audit_events_target_idx;
DROP TABLE licence_attachments, licence_comments;
