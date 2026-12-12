-- +goose Up
-- A confidential request type: its requests are read only by the agents named for it (and, in
-- the help centre, by the people the request belongs to), not by everyone who works in the desk.
ALTER TABLE request_types ADD COLUMN confidential boolean NOT NULL DEFAULT false;

CREATE TABLE request_type_agents (
    request_type_id uuid NOT NULL REFERENCES request_types (id) ON DELETE CASCADE,
    user_id         uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    added_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (request_type_id, user_id)
);
CREATE INDEX request_type_agents_user_idx ON request_type_agents (user_id);
CREATE INDEX request_types_confidential_idx ON request_types (id) WHERE confidential;

-- A confidential request stands alone: nothing that would show it beside another issue (a
-- parent, children, links, a sprint, a release) and no move to another project. The database
-- holds this whichever code path writes, so the listings that read those relations never
-- meet one. SQLSTATE WF001 is reported to the caller as a conflict.
-- +goose StatementBegin
CREATE FUNCTION issue_is_confidential(issue uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM service_requests sr JOIN request_types rt ON rt.id = sr.request_type_id
                   WHERE sr.issue_id = issue AND rt.confidential)
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION issue_is_entangled(issue uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM issues i WHERE i.id = issue AND (i.parent_id IS NOT NULL OR i.sprint_id IS NOT NULL))
        OR EXISTS (SELECT 1 FROM issues c WHERE c.parent_id = issue)
        OR EXISTS (SELECT 1 FROM issue_links l WHERE l.source_id = issue OR l.target_id = issue)
        OR EXISTS (SELECT 1 FROM issue_releases v WHERE v.issue_id = issue)
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION confidential_issue_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.project_id IS DISTINCT FROM OLD.project_id AND issue_is_confidential(NEW.id) THEN
        RAISE EXCEPTION 'a confidential request cannot move to another project' USING ERRCODE = 'WF001';
    END IF;
    IF NEW.sprint_id IS NOT NULL AND (TG_OP = 'INSERT' OR NEW.sprint_id IS DISTINCT FROM OLD.sprint_id) AND issue_is_confidential(NEW.id) THEN
        RAISE EXCEPTION 'a confidential request cannot be in a sprint' USING ERRCODE = 'WF001';
    END IF;
    IF NEW.parent_id IS NOT NULL AND (TG_OP = 'INSERT' OR NEW.parent_id IS DISTINCT FROM OLD.parent_id)
       AND (issue_is_confidential(NEW.id) OR issue_is_confidential(NEW.parent_id)) THEN
        RAISE EXCEPTION 'a confidential request cannot have a parent or children' USING ERRCODE = 'WF001';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER confidential_issue_insert BEFORE INSERT ON issues
    FOR EACH ROW WHEN (NEW.parent_id IS NOT NULL) EXECUTE FUNCTION confidential_issue_guard();
CREATE TRIGGER confidential_issue_update BEFORE UPDATE OF parent_id, sprint_id, project_id ON issues
    FOR EACH ROW EXECUTE FUNCTION confidential_issue_guard();

-- +goose StatementBegin
CREATE FUNCTION confidential_link_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF issue_is_confidential(NEW.source_id) OR issue_is_confidential(NEW.target_id) THEN
        RAISE EXCEPTION 'a confidential request cannot be linked to other issues' USING ERRCODE = 'WF001';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER confidential_link_insert BEFORE INSERT OR UPDATE ON issue_links
    FOR EACH ROW EXECUTE FUNCTION confidential_link_guard();

-- +goose StatementBegin
CREATE FUNCTION confidential_release_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF issue_is_confidential(NEW.issue_id) THEN
        RAISE EXCEPTION 'a confidential request cannot be in a release' USING ERRCODE = 'WF001';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER confidential_release_insert BEFORE INSERT OR UPDATE ON issue_releases
    FOR EACH ROW EXECUTE FUNCTION confidential_release_guard();

-- Becoming confidential: by taking a confidential request type, or when the type is made so.
-- +goose StatementBegin
CREATE FUNCTION confidential_request_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.request_type_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM request_types rt WHERE rt.id = NEW.request_type_id AND rt.confidential)
       AND issue_is_entangled(NEW.issue_id) THEN
        RAISE EXCEPTION 'this issue has a parent, children, links, a sprint or a release, so it cannot become a confidential request' USING ERRCODE = 'WF001';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER confidential_request_write BEFORE INSERT OR UPDATE OF request_type_id ON service_requests
    FOR EACH ROW EXECUTE FUNCTION confidential_request_guard();

-- +goose StatementBegin
CREATE FUNCTION confidential_type_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.confidential AND NOT OLD.confidential
       AND EXISTS (SELECT 1 FROM service_requests sr WHERE sr.request_type_id = NEW.id AND issue_is_entangled(sr.issue_id)) THEN
        RAISE EXCEPTION 'some requests of this type have a parent, children, links, a sprint or a release; remove those first' USING ERRCODE = 'WF001';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER confidential_type_update BEFORE UPDATE OF confidential ON request_types
    FOR EACH ROW EXECUTE FUNCTION confidential_type_guard();

-- +goose Down
DROP TRIGGER confidential_type_update ON request_types;
DROP TRIGGER confidential_request_write ON service_requests;
DROP TRIGGER confidential_release_insert ON issue_releases;
DROP TRIGGER confidential_link_insert ON issue_links;
DROP TRIGGER confidential_issue_update ON issues;
DROP TRIGGER confidential_issue_insert ON issues;
DROP FUNCTION confidential_type_guard();
DROP FUNCTION confidential_request_guard();
DROP FUNCTION confidential_release_guard();
DROP FUNCTION confidential_link_guard();
DROP FUNCTION confidential_issue_guard();
DROP FUNCTION issue_is_entangled(uuid);
DROP FUNCTION issue_is_confidential(uuid);
DROP INDEX request_types_confidential_idx;
DROP TABLE request_type_agents;
ALTER TABLE request_types DROP COLUMN confidential;
