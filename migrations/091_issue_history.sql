-- An issue's history (FR-68) as a projection of its stream (the tracker's
-- projector tracker_history), so its page reads its entries instead of
-- replaying the stream on every render. old and new are the values as
-- stored; project_id names the workflow whose statuses a status's entry
-- names, and is empty on the others.
CREATE TABLE issue_history (
    issue_id   TEXT NOT NULL,
    version    INTEGER NOT NULL,
    position   INTEGER NOT NULL,
    actor      TEXT NOT NULL,
    at         INTEGER NOT NULL,
    type       TEXT NOT NULL,
    field      TEXT NOT NULL,
    old        TEXT NOT NULL,
    new        TEXT NOT NULL,
    project_id TEXT NOT NULL,
    outward    INTEGER NOT NULL,
    PRIMARY KEY (issue_id, version)
) STRICT, WITHOUT ROWID;

-- What an issue's next entry depends on: its project and a SHA-256 of its
-- description, which tells a version of the co-edited description that
-- changed nothing.
CREATE TABLE issue_history_heads (
    issue_id    TEXT PRIMARY KEY,
    project_id  TEXT NOT NULL,
    description BLOB
) STRICT, WITHOUT ROWID;
