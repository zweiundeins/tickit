-- The answers of the API's writes that carried an Idempotency-Key
-- (FR-151.9) and succeeded, per token, person and key: the route and a
-- hash of the request they answered, the status and the body sent. Kept
-- 24 hours (api.Prune, in the hourly sweep); a gone token's and an erased
-- account's go with them.
CREATE TABLE api_idempotency (
    token     TEXT NOT NULL,
    person    TEXT NOT NULL,
    key       TEXT NOT NULL,
    route     TEXT NOT NULL,
    body_hash BLOB NOT NULL,
    status    INTEGER NOT NULL,
    response  BLOB NOT NULL,
    at        INTEGER NOT NULL, -- Unix milliseconds
    PRIMARY KEY (token, person, key)
) STRICT, WITHOUT ROWID;

CREATE INDEX api_idempotency_at ON api_idempotency (at);
CREATE INDEX api_idempotency_person ON api_idempotency (person);
