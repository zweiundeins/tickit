-- One-time upload URLs of the API (FR-151.16): the SHA-256 of each URL's
-- token, never the token, bound to its person, its page or issue, the
-- image id and markup it will store, and its expiry. used_at marks a URL that stored
-- its image; api.Prune deletes a row an hour after it expired.
CREATE TABLE api_uploads (
    hash         BLOB PRIMARY KEY,
    person_id    TEXT NOT NULL,
    subject_kind TEXT NOT NULL,
    subject_id   TEXT NOT NULL,
    image_id     TEXT NOT NULL UNIQUE,
    markup       TEXT NOT NULL,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    used_at      INTEGER
) STRICT;

CREATE INDEX api_uploads_person ON api_uploads (person_id);
CREATE INDEX api_uploads_expiry ON api_uploads (expires_at);
