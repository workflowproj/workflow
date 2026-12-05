-- +goose Up
-- Email to the service desk: a desk's own address, what a new email raises, and who may raise
-- one by email; and the email received, kept while it is processed (and for a while after, for
-- the desk's "Recent emails" and to recognise a message that arrives twice).
ALTER TABLE service_desks
    ADD COLUMN email_address text,
    ADD COLUMN email_request_type_id uuid REFERENCES request_types (id) ON DELETE SET NULL,
    -- customers: only people on the desk's customer list (or who may raise requests in it);
    -- anyone: an unknown sender gets a customer account.
    ADD COLUMN email_senders text NOT NULL DEFAULT 'customers' CHECK (email_senders IN ('customers', 'anyone'));
CREATE UNIQUE INDEX service_desks_email_idx ON service_desks (lower(email_address)) WHERE email_address IS NOT NULL;

ALTER TABLE service_requests DROP CONSTRAINT service_requests_channel_check;
ALTER TABLE service_requests ADD CONSTRAINT service_requests_channel_check CHECK (channel IN ('portal', 'agent', 'email'));

CREATE TABLE inbound_emails (
    id            bigserial PRIMARY KEY,
    -- The Message-ID (or one made from the content): the same message is stored once.
    message_id    text NOT NULL UNIQUE,
    received_via  text NOT NULL CHECK (received_via IN ('webhook', 'imap')),
    -- The recipient the delivering service reported, when it did.
    envelope_to   text,
    from_address  text NOT NULL DEFAULT '',
    subject       text NOT NULL DEFAULT '',
    size          integer NOT NULL,
    -- The message as received; cleared after 30 days (the row goes after 90).
    raw           bytea,
    project_id    uuid REFERENCES projects (id) ON DELETE CASCADE,
    status        text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processed', 'ignored', 'rejected')),
    -- What a processed email became: a new request, or a reply on one.
    outcome       text CHECK (outcome IN ('request', 'reply')),
    -- Why an email was ignored or rejected.
    reason        text,
    issue_id      uuid REFERENCES issues (id) ON DELETE SET NULL,
    comment_id    uuid REFERENCES comments (id) ON DELETE SET NULL,
    -- The sender got a customer account from this email.
    new_customer  boolean NOT NULL DEFAULT false,
    received_at   timestamptz NOT NULL DEFAULT now(),
    processed_at  timestamptz
);
CREATE INDEX inbound_emails_project_idx ON inbound_emails (project_id, received_at DESC);
CREATE INDEX inbound_emails_sender_idx ON inbound_emails (project_id, from_address, received_at);
CREATE INDEX inbound_emails_received_idx ON inbound_emails (received_at);

-- +goose Down
DROP TABLE inbound_emails;
DELETE FROM service_requests WHERE channel = 'email';
ALTER TABLE service_requests DROP CONSTRAINT service_requests_channel_check;
ALTER TABLE service_requests ADD CONSTRAINT service_requests_channel_check CHECK (channel IN ('portal', 'agent'));
DROP INDEX service_desks_email_idx;
ALTER TABLE service_desks DROP COLUMN email_senders, DROP COLUMN email_request_type_id, DROP COLUMN email_address;
