-- +goose Up
-- What a desk calls the people it supports: an HR desk has employees, not customers.
ALTER TABLE service_desks
    ADD COLUMN requester_term text NOT NULL DEFAULT 'customer'
        CHECK (requester_term IN ('customer', 'employee', 'colleague', 'client', 'requester'));

-- +goose Down
ALTER TABLE service_desks DROP COLUMN requester_term;
