-- name: GetBranding :one
SELECT * FROM branding WHERE id = 1;

-- name: UpdateBranding :one
UPDATE branding SET product_name = @product_name, accent_color = @accent_color, login_message = @login_message, updated_at = now()
WHERE id = 1
RETURNING *;

-- name: SetBrandingLogo :exec
UPDATE branding SET logo_id = sqlc.narg('logo_id'), updated_at = now() WHERE id = 1;

-- name: CreateLogo :one
INSERT INTO logos (data, content_type) VALUES (@data, @content_type) RETURNING id;

-- name: GetLogo :one
SELECT * FROM logos WHERE id = $1;

-- name: DeleteLogo :exec
DELETE FROM logos WHERE id = $1;

-- name: SetProjectLogo :exec
UPDATE projects SET logo_id = sqlc.narg('logo_id'), updated_at = now() WHERE id = @id;

-- name: SetProjectColor :exec
UPDATE projects SET color = @color, updated_at = now() WHERE id = @id;
