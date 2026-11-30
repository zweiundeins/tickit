-- A space's own page templates (FR-92): a page's document saved under a
-- name by the space's Admin. Commands write the rows; names are unique in
-- a space without regard to case. The seeded templates stay in the seed.
CREATE TABLE space_templates (
    id         TEXT PRIMARY KEY,           -- UUIDv7
    space_id   TEXT NOT NULL,
    name       TEXT NOT NULL,
    doc        TEXT NOT NULL,              -- the document as prosemirror-go writes it
    created_by TEXT NOT NULL,
    created_at INTEGER NOT NULL            -- Unix milliseconds
) STRICT;

CREATE UNIQUE INDEX space_templates_name ON space_templates (space_id, name COLLATE NOCASE);
