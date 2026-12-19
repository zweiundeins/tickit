-- A project's key may change (FR-07). scope_keys keeps every key a scope
-- had before its key now, which scopes holds: still its own, so no other
-- scope of the kind takes it, and the scope may take it back. Written by
-- the command that changes a key, never by a projector.
CREATE TABLE scope_keys (
    kind     TEXT NOT NULL CHECK (kind IN ('project', 'space')),
    key      TEXT NOT NULL,
    scope_id TEXT NOT NULL,
    PRIMARY KEY (kind, key)
) STRICT, WITHOUT ROWID;

CREATE INDEX scope_keys_scope ON scope_keys (kind, scope_id);

-- issue_keys holds an issue's key under each key its project had, so a
-- number has a row per project key: the unique (project_id, number) goes.
-- The project's stream still gives each number once.
CREATE TABLE issue_keys_new (
    key        TEXT PRIMARY KEY,
    project_id TEXT NOT NULL,
    number     INTEGER NOT NULL,
    issue_id   TEXT NOT NULL
) STRICT, WITHOUT ROWID;

INSERT INTO issue_keys_new (key, project_id, number, issue_id) SELECT key, project_id, number, issue_id FROM issue_keys;
DROP TABLE issue_keys;
ALTER TABLE issue_keys_new RENAME TO issue_keys;

CREATE INDEX issue_keys_issue ON issue_keys (issue_id);
CREATE INDEX issue_keys_number ON issue_keys (project_id, number);
