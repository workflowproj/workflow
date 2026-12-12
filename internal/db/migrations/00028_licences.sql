-- +goose Up
-- The software licence register: an optional section of a project that records what the
-- organisation pays for, who holds the seats and when each licence renews.
ALTER TABLE projects ADD COLUMN licences boolean NOT NULL DEFAULT false;

CREATE TABLE licences (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id      uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name            text NOT NULL,
    vendor          text NOT NULL DEFAULT '',
    notes           text NOT NULL DEFAULT '',
    owner_id        uuid REFERENCES users (id) ON DELETE SET NULL,
    status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'trial', 'cancelled', 'expired')),
    -- How it is licensed: to named people, to a number of people at once (floating), or to
    -- everyone (site), which has no seats.
    model           text NOT NULL CHECK (model IN ('named', 'floating', 'site')),
    seats_purchased integer CHECK (seats_purchased IS NULL OR seats_purchased >= 0),
    -- Entered by hand for floating licences (e.g. the peak in use). For named licences the
    -- seats in use are the rows of licence_seats, and for site licences there are none.
    seats_in_use    integer CHECK (seats_in_use IS NULL OR seats_in_use >= 0),
    -- The price of one seat or of the whole licence, for one billing period.
    cost_amount     numeric(14, 2) NOT NULL DEFAULT 0 CHECK (cost_amount >= 0),
    currency        text NOT NULL DEFAULT 'USD' CHECK (currency ~ '^[A-Z]{3}$'),
    cost_basis      text NOT NULL DEFAULT 'total' CHECK (cost_basis IN ('per_seat', 'total')),
    billing_period  text NOT NULL DEFAULT 'annual' CHECK (billing_period IN ('monthly', 'quarterly', 'annual', 'one_time')),
    start_date      date,
    end_date        date,
    renewal_date    date,
    auto_renew      boolean NOT NULL DEFAULT false,
    -- Days before the renewal date by which the vendor must be told not to renew.
    notice_days     integer NOT NULL DEFAULT 0 CHECK (notice_days >= 0),
    cost_centre     text NOT NULL DEFAULT '',
    reference       text NOT NULL DEFAULT '',
    contract_url    text NOT NULL DEFAULT '',
    -- The licence key or activation code, sealed with the server's key; '' when none is kept.
    key_enc         text NOT NULL DEFAULT '',
    key_hint        text NOT NULL DEFAULT '',
    created_by      uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (model <> 'site' OR (seats_purchased IS NULL AND cost_basis = 'total'))
);
CREATE INDEX licences_project_idx ON licences (project_id, lower(name));
CREATE INDEX licences_renewal_idx ON licences (renewal_date) WHERE renewal_date IS NOT NULL;

-- Who holds a seat: a person with an account here, or someone named by hand.
CREATE TABLE licence_seats (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    licence_id   uuid NOT NULL REFERENCES licences (id) ON DELETE CASCADE,
    user_id      uuid REFERENCES users (id) ON DELETE CASCADE,
    holder_name  text NOT NULL DEFAULT '',
    holder_email text NOT NULL DEFAULT '',
    note         text NOT NULL DEFAULT '',
    assigned_by  uuid REFERENCES users (id) ON DELETE SET NULL,
    assigned_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (user_id IS NOT NULL OR holder_name <> '')
);
CREATE UNIQUE INDEX licence_seats_user_idx ON licence_seats (licence_id, user_id) WHERE user_id IS NOT NULL;
CREATE INDEX licence_seats_licence_idx ON licence_seats (licence_id);
CREATE INDEX licence_seats_holder_idx ON licence_seats (user_id) WHERE user_id IS NOT NULL;

-- Renewal reminders already sent, so each goes out once per renewal date.
CREATE TABLE licence_reminders (
    licence_id   uuid NOT NULL REFERENCES licences (id) ON DELETE CASCADE,
    due_date     date NOT NULL,
    days_before  integer NOT NULL,
    sent_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (licence_id, due_date, days_before)
);

-- Notifications that are not about an issue say where they lead.
ALTER TABLE notifications ADD COLUMN link text NOT NULL DEFAULT '';

-- Whoever administers projects can manage their licences; other roles can be given it.
UPDATE roles SET permissions = array_append(permissions, 'licence.manage'), updated_at = now()
WHERE 'project.admin' = ANY (permissions) AND NOT 'licence.manage' = ANY (permissions);

-- +goose Down
UPDATE roles SET permissions = array_remove(permissions, 'licence.manage');
ALTER TABLE notifications DROP COLUMN link;
DROP TABLE licence_reminders, licence_seats, licences;
ALTER TABLE projects DROP COLUMN licences;
