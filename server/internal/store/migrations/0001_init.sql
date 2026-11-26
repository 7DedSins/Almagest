-- Catalog schema. The runner records this file as version "0001_init".

-- Accounts. Sign-in reads these tables. A scan does not write them.

-- users is one account. role is "owner" or "reader".
-- An owner row means setup is finished. The setup code is not stored here.
CREATE TABLE users (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE COLLATE NOCASE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('owner', 'reader')),
    created_at TEXT NOT NULL,
    disabled_at TEXT
);

-- credentials is one secret for a user. kind is "session", "app_token", "app_password", or "scan_token".
-- secret_hash stores the hash, not the secret. user_id references users, and deleting that user deletes these rows.
CREATE TABLE credentials (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('session', 'app_token', 'app_password', 'scan_token')),
    secret_hash TEXT NOT NULL UNIQUE,
    label TEXT NOT NULL,
    scopes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    last_used_at TEXT,
    expires_at TEXT,
    revoked_at TEXT
);

-- credentials_user looks up every secret for one user_id.
CREATE INDEX credentials_user ON credentials(user_id);

-- Sources and the files a scan sees. The scanner owns these rows.

-- sources is one library folder. state is "OK", "DEGRADED", "UNREACHABLE", "STALE", or "NEVER_SCANNED".
-- last_file_count is the number the shrink guard compares with the next walk.
CREATE TABLE sources (
    id TEXT PRIMARY KEY,
    driver TEXT NOT NULL,
    display_name TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('OK', 'DEGRADED', 'UNREACHABLE', 'STALE', 'NEVER_SCANNED')),
    state_detail TEXT,
    last_good_scan_at TEXT,
    last_file_count INTEGER
);

-- Catalog. A scan fills the title and the people, series, and subject links.
-- locked_fields and hidden_at belong to the owner. A scan does not overwrite them.

-- books is one title. page_count is a whole number. cover_key, cover_palette, and cover_thumbhash
-- are filled when a cover is read. hidden_at hides the book and does not delete the row.
CREATE TABLE books (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    sort_title TEXT NOT NULL,
    subtitle TEXT,
    description TEXT,
    language TEXT,
    publisher TEXT,
    published TEXT,
    identifiers TEXT,
    page_count INTEGER,
    cover_key TEXT,
    cover_palette TEXT,
    cover_thumbhash TEXT,
    added_at TEXT NOT NULL,
    locked_fields TEXT NOT NULL DEFAULT '',
    hidden_at TEXT
);

-- files is one EPUB or PDF. source_id references sources. book_id references books after metadata is attached.
-- (source_id, path) is unique. presence is "PRESENT", "ABSENT_ONCE", or "MISSING".
-- sha256 stays empty until a later milestone copies the file.
CREATE TABLE files (
    id TEXT PRIMARY KEY,
    source_id TEXT NOT NULL REFERENCES sources(id),
    path TEXT NOT NULL,
    size INTEGER NOT NULL,
    mtime TEXT NOT NULL,
    format TEXT NOT NULL CHECK (format IN ('EPUB', 'PDF')),
    sha256 TEXT,
    presence TEXT NOT NULL CHECK (presence IN ('PRESENT', 'ABSENT_ONCE', 'MISSING')),
    first_seen_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    meta_error TEXT,
    book_id TEXT REFERENCES books(id),
    UNIQUE (source_id, path)
);

-- files_sha finds a file by content hash. files_book finds the files of one book.
-- files_folder finds the files under one source path.
CREATE INDEX files_sha ON files(sha256);
CREATE INDEX files_book ON files(book_id);
CREATE INDEX files_folder ON files(source_id, path);

-- scan_runs is one walk of a source. source_id references sources.
-- outcome is "OK", "PARTIAL", "REJECTED_SHRINK", "REJECTED_EMPTY", or "FAILED".
-- A rejected run is kept here and does not change the files rows.
CREATE TABLE scan_runs (
    id TEXT PRIMARY KEY,
    source_id TEXT NOT NULL REFERENCES sources(id),
    scope_path TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL,
    finished_at TEXT,
    outcome TEXT CHECK (outcome IN ('OK', 'PARTIAL', 'REJECTED_SHRINK', 'REJECTED_EMPTY', 'FAILED')),
    files_seen INTEGER,
    files_new INTEGER,
    files_changed INTEGER,
    detail TEXT
);

-- people is one author or other name. book_people links that person to a book.
-- role defaults to "author". Deleting the book deletes the link. The person row stays.
CREATE TABLE people (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    sort_name TEXT NOT NULL,
    UNIQUE (name)
);

CREATE TABLE book_people (
    book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    person_id TEXT NOT NULL REFERENCES people(id),
    role TEXT NOT NULL DEFAULT 'author',
    position INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (book_id, person_id, role)
);

-- series is one series name. book_series.position is REAL, so a value such as 1.5 is kept.
CREATE TABLE series (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE book_series (
    book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    series_id TEXT NOT NULL REFERENCES series(id),
    position REAL,
    PRIMARY KEY (book_id, series_id)
);

-- subjects is one subject name, compared without regard to case.
-- book_subjects links a book to a subject. Deleting the book deletes the link.
CREATE TABLE subjects (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE COLLATE NOCASE
);

CREATE TABLE book_subjects (
    book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    subject_id TEXT NOT NULL REFERENCES subjects(id),
    PRIMARY KEY (book_id, subject_id)
);

-- Shelves mirror folders in a source. A scan owns them. They are not the reader's own collections.

-- shelves is one folder. source_id references sources. parent_id references shelves.
-- (source_id, path) is unique.
CREATE TABLE shelves (
    id TEXT PRIMARY KEY,
    source_id TEXT NOT NULL REFERENCES sources(id),
    path TEXT NOT NULL,
    parent_id TEXT REFERENCES shelves(id),
    name TEXT NOT NULL,
    UNIQUE (source_id, path)
);

-- shelf_books puts one book on one shelf. Deleting the shelf or the book deletes the link.
CREATE TABLE shelf_books (
    shelf_id TEXT NOT NULL REFERENCES shelves(id) ON DELETE CASCADE,
    book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    PRIMARY KEY (shelf_id, book_id)
);
