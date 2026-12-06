-- +goose Up
-- Archived projects (archived_at, since the first migration) are read-only and hidden from lists,
-- pickers and search until restored. Who archived it is shown with the project.
ALTER TABLE projects ADD COLUMN archived_by uuid REFERENCES users (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE projects DROP COLUMN archived_by;
