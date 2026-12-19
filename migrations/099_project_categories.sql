-- Project categories (FR-159): a site admin's, written by their commands;
-- names are unique without regard to case, which the commands check
-- beyond ASCII. A project's category is a field of its stream, which
-- tracker_projects keeps in projects.category ('' for none).
CREATE TABLE project_categories (
    id          TEXT PRIMARY KEY,           -- UUIDv7
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_by  TEXT NOT NULL,
    created_at  INTEGER NOT NULL            -- Unix milliseconds
) STRICT;

CREATE UNIQUE INDEX project_categories_name ON project_categories (name COLLATE NOCASE);

ALTER TABLE projects ADD COLUMN category TEXT NOT NULL DEFAULT '';
