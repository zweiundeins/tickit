-- Personal API tokens (FR-153): the SHA-256 of each token, never the token
-- (NFR-08). A revoked token's row goes; an expired one stays 30 days, so
-- its account sees why it stopped. last_used_at is stored by the hourly
-- sweep from memory, since a GET writes nothing (FR-151.14). AUTOINCREMENT:
-- a revoked token's id never names another token.
CREATE TABLE api_tokens (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    person_id    TEXT NOT NULL,
    hash         BLOB NOT NULL UNIQUE,
    name         TEXT NOT NULL,
    write        INTEGER NOT NULL,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER,          -- null: never
    last_used_at INTEGER           -- null: never used
) STRICT;

CREATE INDEX api_tokens_person ON api_tokens (person_id);
CREATE INDEX api_tokens_expiry ON api_tokens (expires_at) WHERE expires_at IS NOT NULL;
