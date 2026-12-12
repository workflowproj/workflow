-- +goose Up
-- Branding: the organisation's own name, logo, colour and sign-in message, and a logo and
-- colour per project (a service desk's help centre and emails carry its project's).

-- Logos are small images served to anyone who has their address (emails and the sign-in page
-- load them without a session), so each upload gets a new random id.
CREATE TABLE logos (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    data         bytea NOT NULL,
    content_type text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE branding (
    id            int PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    product_name  text NOT NULL DEFAULT '' CHECK (char_length(product_name) <= 40),
    accent_color  text NOT NULL DEFAULT '' CHECK (accent_color = '' OR accent_color ~ '^#[0-9a-f]{6}$'),
    login_message text NOT NULL DEFAULT '' CHECK (char_length(login_message) <= 500),
    logo_id       uuid REFERENCES logos (id) ON DELETE SET NULL,
    updated_at    timestamptz NOT NULL DEFAULT now()
);
INSERT INTO branding (id) VALUES (1);

ALTER TABLE projects
    ADD COLUMN color   text NOT NULL DEFAULT '' CHECK (color = '' OR color ~ '^#[0-9a-f]{6}$'),
    ADD COLUMN logo_id uuid REFERENCES logos (id) ON DELETE SET NULL;

ALTER TABLE service_desks
    ADD COLUMN portal_heading text NOT NULL DEFAULT '' CHECK (char_length(portal_heading) <= 120);

-- +goose Down
ALTER TABLE service_desks DROP COLUMN portal_heading;
ALTER TABLE projects DROP COLUMN logo_id, DROP COLUMN color;
DROP TABLE branding;
DROP TABLE logos;
