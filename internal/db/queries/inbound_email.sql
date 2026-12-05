-- Email to the service desk (see servicedesk/inbound.go).

-- name: InsertInboundEmail :one
-- No row when the message was stored already.
INSERT INTO inbound_emails (message_id, received_via, envelope_to, from_address, subject, size, raw, status, reason, project_id, processed_at)
VALUES (@message_id, @received_via, sqlc.narg(envelope_to), @from_address, @subject, @size, @raw, @status, sqlc.narg(reason), sqlc.narg(project_id),
        CASE WHEN @status::text = 'pending' THEN NULL ELSE now() END)
ON CONFLICT (message_id) DO NOTHING
RETURNING id;

-- name: GetInboundEmail :one
SELECT * FROM inbound_emails WHERE id = $1;

-- name: FinishInboundEmail :execrows
-- Records what became of an email, once: no row changes when it was finished already.
UPDATE inbound_emails SET status = @status, outcome = sqlc.narg(outcome), reason = sqlc.narg(reason),
    project_id = COALESCE(sqlc.narg(project_id), project_id), issue_id = sqlc.narg(issue_id), comment_id = sqlc.narg(comment_id),
    new_customer = @new_customer, processed_at = now()
WHERE id = @id AND status = 'pending';

-- name: ListInboundEmails :many
SELECT id, message_id, received_via, from_address, subject, size, status, outcome, reason, issue_id, received_at, processed_at
FROM inbound_emails WHERE project_id = $1 ORDER BY received_at DESC, id DESC LIMIT 50;

-- name: CountRecentInboundFrom :one
-- Emails from one sender a desk acted on since a time (the per-sender limit).
SELECT count(*) FROM inbound_emails
WHERE project_id = @project_id AND from_address = @from_address AND received_at > @since AND status = 'processed';

-- name: CountRecentNewCustomers :one
SELECT count(*) FROM inbound_emails WHERE project_id = @project_id AND new_customer AND received_at > @since;

-- name: LatestInboundEmail :one
SELECT received_at FROM inbound_emails ORDER BY received_at DESC LIMIT 1;

-- name: ClearInboundEmailContent :exec
-- Forgets the content of old email (the record of what became of it stays a while longer).
UPDATE inbound_emails SET raw = NULL WHERE raw IS NOT NULL AND received_at < $1;

-- name: DeleteInboundEmails :exec
DELETE FROM inbound_emails WHERE received_at < $1;

-- name: GetServiceDeskByEmail :one
SELECT * FROM service_desks WHERE lower(email_address) = lower(@address::text);

-- name: ListServiceDeskEmailAddresses :many
SELECT lower(email_address)::text FROM service_desks WHERE email_address IS NOT NULL;

-- name: UpdateServiceDeskEmail :one
UPDATE service_desks SET email_address = sqlc.narg(email_address), email_request_type_id = sqlc.narg(email_request_type_id),
    email_senders = @email_senders, updated_at = now()
WHERE project_id = @project_id
RETURNING *;

-- name: RecordMailboxPoll :exec
-- A poll of the IMAP mailbox: error is NULL when it worked.
INSERT INTO inbound_mailbox_status (id, last_poll_at, last_success_at, last_error, last_fetched)
VALUES (1, now(), CASE WHEN sqlc.narg(error)::text IS NULL THEN now() END, sqlc.narg(error), @fetched)
ON CONFLICT (id) DO UPDATE SET last_poll_at = now(),
    last_success_at = CASE WHEN EXCLUDED.last_error IS NULL THEN now() ELSE inbound_mailbox_status.last_success_at END,
    last_error = EXCLUDED.last_error, last_fetched = EXCLUDED.last_fetched;

-- name: GetMailboxStatus :one
SELECT * FROM inbound_mailbox_status WHERE id = 1;
