-- name: SetProjectLicences :one
UPDATE projects SET licences = @licences, updated_at = now() WHERE id = @id RETURNING *;

-- name: CreateLicence :one
INSERT INTO licences (project_id, name, vendor, notes, owner_id, status, model, seats_purchased, seats_in_use,
    cost_amount, currency, cost_basis, billing_period, start_date, end_date, renewal_date, auto_renew, notice_days,
    cost_centre, reference, contract_url, key_enc, key_hint, created_by)
VALUES (@project_id, @name, @vendor, @notes, @owner_id, @status, @model, @seats_purchased, @seats_in_use,
    @cost_amount, @currency, @cost_basis, @billing_period, @start_date, @end_date, @renewal_date, @auto_renew, @notice_days,
    @cost_centre, @reference, @contract_url, @key_enc, @key_hint, @created_by)
RETURNING *;

-- name: UpdateLicence :one
UPDATE licences SET name = @name, vendor = @vendor, notes = @notes, owner_id = @owner_id, status = @status, model = @model,
    seats_purchased = @seats_purchased, seats_in_use = @seats_in_use, cost_amount = @cost_amount, currency = @currency,
    cost_basis = @cost_basis, billing_period = @billing_period, start_date = @start_date, end_date = @end_date,
    renewal_date = @renewal_date, auto_renew = @auto_renew, notice_days = @notice_days, cost_centre = @cost_centre,
    reference = @reference, contract_url = @contract_url, key_enc = @key_enc, key_hint = @key_hint, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: GetLicence :one
SELECT * FROM licences WHERE id = $1;

-- name: LockLicence :one
SELECT * FROM licences WHERE id = $1 FOR UPDATE;

-- name: DeleteLicence :exec
DELETE FROM licences WHERE id = $1;

-- name: ListLicences :many
-- The licences of some projects with how many seats are held by named people.
SELECT sqlc.embed(l), (SELECT count(*) FROM licence_seats s WHERE s.licence_id = l.id)::int AS holders
FROM licences l
WHERE l.project_id = ANY(@project_ids::uuid[])
  AND (sqlc.narg(holder_id)::uuid IS NULL OR EXISTS (SELECT 1 FROM licence_seats s WHERE s.licence_id = l.id AND s.user_id = sqlc.narg(holder_id)))
ORDER BY lower(l.name), l.id
LIMIT @lim;

-- name: CountLicenceSeats :one
SELECT count(*)::int FROM licence_seats WHERE licence_id = $1;

-- name: ListLicenceSeats :many
SELECT s.*, coalesce(u.display_name, '')::text AS user_name, coalesce(u.email, '')::text AS user_email, coalesce(u.active, false)::bool AS user_active
FROM licence_seats s
LEFT JOIN users u ON u.id = s.user_id
WHERE s.licence_id = $1
ORDER BY lower(coalesce(u.display_name, s.holder_name)), s.id;

-- name: CreateLicenceSeat :one
INSERT INTO licence_seats (licence_id, user_id, holder_name, holder_email, note, assigned_by)
VALUES (@licence_id, @user_id, @holder_name, @holder_email, @note, @assigned_by)
RETURNING *;

-- name: GetLicenceSeat :one
SELECT * FROM licence_seats WHERE id = $1;

-- name: DeleteLicenceSeat :exec
DELETE FROM licence_seats WHERE id = $1;

-- name: LicencesDueForReminder :many
-- Active licences of unarchived projects with the section on, whose renewal date, or the last
-- day to give notice when they renew by themselves, falls within the window.
SELECT sqlc.embed(l), p.key AS project_key, p.name AS project_name,
    (CASE WHEN l.auto_renew THEN l.renewal_date - l.notice_days ELSE l.renewal_date END)::date AS due_date
FROM licences l
JOIN projects p ON p.id = l.project_id
WHERE p.licences AND p.archived_at IS NULL
  AND l.status IN ('active', 'trial') AND l.renewal_date IS NOT NULL AND l.owner_id IS NOT NULL
  AND (CASE WHEN l.auto_renew THEN l.renewal_date - l.notice_days ELSE l.renewal_date END)
      BETWEEN @today::date AND @until::date
ORDER BY l.id;

-- name: MarkLicenceReminder :execrows
INSERT INTO licence_reminders (licence_id, due_date, days_before) VALUES (@licence_id, @due_date, @days_before)
ON CONFLICT DO NOTHING;

-- name: CreateLinkNotification :exec
-- A notification about something other than an issue; link is where it leads.
INSERT INTO notifications (user_id, kind, title, body, link, actor_id, email_delivery)
VALUES (@user_id, @kind, @title, @body, @link, @actor_id, @email_delivery);

-- name: RecentLinkNotificationExists :one
SELECT EXISTS (
    SELECT 1 FROM notifications
    WHERE user_id = @user_id AND issue_id IS NULL AND link = @link AND kind = @kind AND title = @title
      AND created_at > now() - interval '1 day'
);

-- name: ListLicenceComments :many
SELECT c.*, coalesce(u.display_name, '')::text AS author_name, coalesce(u.email, '')::text AS author_email,
    coalesce(u.kind, 'human')::text AS author_kind
FROM licence_comments c
LEFT JOIN users u ON u.id = c.author_id
WHERE c.licence_id = $1
ORDER BY c.created_at, c.id
LIMIT 2000;

-- name: CountLicenceComments :one
SELECT count(*)::int FROM licence_comments WHERE licence_id = $1;

-- name: CreateLicenceComment :one
INSERT INTO licence_comments (licence_id, author_id, body) VALUES (@licence_id, @author_id, @body) RETURNING *;

-- name: GetLicenceComment :one
SELECT * FROM licence_comments WHERE id = $1;

-- name: UpdateLicenceComment :one
UPDATE licence_comments SET body = @body, edited_at = now() WHERE id = @id RETURNING *;

-- name: DeleteLicenceComment :exec
DELETE FROM licence_comments WHERE id = $1;

-- name: ListLicenceAttachments :many
SELECT a.*, coalesce(u.display_name, '')::text AS uploader_name, coalesce(u.email, '')::text AS uploader_email
FROM licence_attachments a
LEFT JOIN users u ON u.id = a.uploader_id
WHERE a.licence_id = $1
ORDER BY a.created_at, a.id;

-- name: CountLicenceAttachments :one
SELECT count(*)::int FROM licence_attachments WHERE licence_id = $1;

-- name: CreateLicenceAttachment :one
INSERT INTO licence_attachments (licence_id, uploader_id, filename, content_type, size_bytes, object_key)
VALUES (@licence_id, @uploader_id, @filename, @content_type, @size_bytes, @object_key)
RETURNING *;

-- name: GetLicenceAttachment :one
SELECT * FROM licence_attachments WHERE id = $1;

-- name: DeleteLicenceAttachment :exec
DELETE FROM licence_attachments WHERE id = $1;

-- name: LicenceAttachmentKeys :many
-- Where the files of one licence are stored, to delete them with it.
SELECT object_key FROM licence_attachments WHERE licence_id = $1;

-- name: ProjectLicenceAttachmentKeys :many
SELECT a.object_key FROM licence_attachments a JOIN licences l ON l.id = a.licence_id WHERE l.project_id = $1;

-- name: LicenceHistory :many
-- A licence's audit entries, newest first.
SELECT e.id, e.action, e.actor_id, e.actor_type, e.data, e.created_at, coalesce(u.display_name, '')::text AS actor_name
FROM audit_events e
LEFT JOIN users u ON u.id = e.actor_id
WHERE e.target_type = 'licence' AND e.target_id = @licence_id::text
ORDER BY e.id DESC
LIMIT @lim;
