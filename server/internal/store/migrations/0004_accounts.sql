-- The first account. The runner records this file as version "0004_accounts". The table users is there since 0001.

-- setup_code is the code that "almagest setup" printed last. Only the id 1 is allowed, so there is at most one row.
-- code_hash is its SHA-256. The code itself is never saved. The row goes away when the owner account is made.
CREATE TABLE setup_code (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    code_hash TEXT NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
) STRICT;
