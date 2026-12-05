-- +goose Up
-- The IMAP mailbox's last poll (one row), shown in Administration → Email.
CREATE TABLE inbound_mailbox_status (
    id              int PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    last_poll_at    timestamptz NOT NULL,
    last_success_at timestamptz,
    last_error      text,
    last_fetched    int NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE inbound_mailbox_status;
