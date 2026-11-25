-- Almagest — draft SQLite schema (design draft, 2026-11-16).
-- Becomes server/internal/store/migrations/0001_init.sql in M1.
-- After M1 the migrations are the truth and this file is regenerated from them.
--
-- Conventions
--   * ids are 26-char ULIDs as TEXT unless noted; times are UTC ISO-8601 TEXT.
--   * "scanner-owned" columns may be overwritten by a scan; "user-owned" never are.
--   * nothing here is deleted by a scan (AGENTS.md invariants 2–4).
--   * PRAGMA journal_mode=WAL; foreign_keys=ON; busy_timeout set by the server.

-- ───────────────────────── accounts ─────────────────────────

CREATE TABLE users (
  id            TEXT PRIMARY KEY,
  username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash TEXT NOT NULL,                 -- argon2id, encoded
  role          TEXT NOT NULL CHECK (role IN ('owner','reader')),
  created_at    TEXT NOT NULL,
  disabled_at   TEXT
);

-- Browser sessions (cookie) and app tokens (bearer). Only a hash is stored.
CREATE TABLE credentials (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind         TEXT NOT NULL CHECK (kind IN ('session','app_token','app_password','scan_token')),
  secret_hash  TEXT NOT NULL UNIQUE,           -- sha256 of the secret
  label        TEXT NOT NULL,                  -- "Chrome on laptop", "Phone app", "Aethoria OPDS"
  scopes       TEXT NOT NULL DEFAULT '',       -- space-separated; scan_token = 'scan'
  created_at   TEXT NOT NULL,
  last_used_at TEXT,
  expires_at   TEXT,
  revoked_at   TEXT
);
CREATE INDEX credentials_user ON credentials(user_id);

-- Single-use, short-lived tickets that let an embedded reader obtain a session.
CREATE TABLE reader_tickets (
  secret_hash TEXT PRIMARY KEY,
  user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  book_id     TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  expires_at  TEXT NOT NULL,
  used_at     TEXT
);

-- ───────────────────────── sources and files ─────────────────────────

CREATE TABLE sources (
  id            TEXT PRIMARY KEY,              -- from config, e.g. 'pikpak-books'
  driver        TEXT NOT NULL,
  display_name  TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('OK','DEGRADED','UNREACHABLE','STALE','NEVER_SCANNED')),
  state_detail  TEXT,
  last_good_scan_at TEXT,
  last_file_count   INTEGER                    -- for the shrink guard
);

-- One row per file seen in a source. Scanner-owned.
CREATE TABLE files (
  id            TEXT PRIMARY KEY,
  source_id     TEXT NOT NULL REFERENCES sources(id),
  path          TEXT NOT NULL,                 -- relative to the source root
  size          INTEGER NOT NULL,
  mtime         TEXT NOT NULL,
  format        TEXT NOT NULL CHECK (format IN ('EPUB','PDF')),
  sha256        TEXT,                          -- NULL until first hydrated
  presence      TEXT NOT NULL CHECK (presence IN ('PRESENT','ABSENT_ONCE','MISSING')),
  first_seen_at TEXT NOT NULL,
  last_seen_at  TEXT NOT NULL,
  meta_error    TEXT,                          -- why metadata could not be read, if so
  book_id       TEXT REFERENCES books(id),
  UNIQUE (source_id, path)
);
CREATE INDEX files_sha    ON files(sha256);
CREATE INDEX files_book   ON files(book_id);
CREATE INDEX files_folder ON files(source_id, path);

-- Rejected or accepted scan runs, for the admin page and for audit.
CREATE TABLE scan_runs (
  id           TEXT PRIMARY KEY,
  source_id    TEXT NOT NULL REFERENCES sources(id),
  scope_path   TEXT NOT NULL DEFAULT '',
  started_at   TEXT NOT NULL,
  finished_at  TEXT,
  outcome      TEXT CHECK (outcome IN ('OK','PARTIAL','REJECTED_SHRINK','REJECTED_EMPTY','FAILED')),
  files_seen   INTEGER,
  files_new    INTEGER,
  files_changed INTEGER,
  detail       TEXT
);

-- ───────────────────────── catalog ─────────────────────────

CREATE TABLE books (
  id             TEXT PRIMARY KEY,
  -- scanner-owned
  title          TEXT NOT NULL,
  sort_title     TEXT NOT NULL,
  subtitle       TEXT,
  description    TEXT,                          -- sanitised to plain text at scan
  language       TEXT,
  publisher      TEXT,
  published      TEXT,
  identifiers    TEXT,                          -- JSON object: isbn, uuid, ...
  page_count     INTEGER,                       -- PDFs; print pages when a page list exists
  cover_key      TEXT,                          -- content hash of the cover original
  cover_palette  TEXT,                          -- JSON: dominant, muted, on-colour, for instant theming
  cover_thumbhash TEXT,
  added_at       TEXT NOT NULL,
  -- user-owned edits to scanner fields win over later scans
  locked_fields  TEXT NOT NULL DEFAULT '',      -- space-separated column names the owner edited
  hidden_at      TEXT                           -- "remove from library": hides, never deletes
);

CREATE TABLE people (
  id        TEXT PRIMARY KEY,
  name      TEXT NOT NULL,
  sort_name TEXT NOT NULL,
  UNIQUE (name)
);
CREATE TABLE book_people (
  book_id   TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  person_id TEXT NOT NULL REFERENCES people(id),
  role      TEXT NOT NULL DEFAULT 'author',
  position  INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (book_id, person_id, role)
);

CREATE TABLE series (
  id   TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE
);
CREATE TABLE book_series (
  book_id   TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  series_id TEXT NOT NULL REFERENCES series(id),
  position  REAL,
  PRIMARY KEY (book_id, series_id)
);

CREATE TABLE subjects (
  id   TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE
);
CREATE TABLE book_subjects (
  book_id    TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  subject_id TEXT NOT NULL REFERENCES subjects(id),
  PRIMARY KEY (book_id, subject_id)
);

-- Shelves mirror folders in a source. Scanner-owned.
CREATE TABLE shelves (
  id         TEXT PRIMARY KEY,
  source_id  TEXT NOT NULL REFERENCES sources(id),
  path       TEXT NOT NULL,
  parent_id  TEXT REFERENCES shelves(id),
  name       TEXT NOT NULL,
  UNIQUE (source_id, path)
);
CREATE TABLE shelf_books (
  shelf_id TEXT NOT NULL REFERENCES shelves(id) ON DELETE CASCADE,
  book_id  TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  PRIMARY KEY (shelf_id, book_id)
);

-- Derived, rebuildable artifacts: reflowed EPUBs, extracted text, rendered covers.
CREATE TABLE artifacts (
  id              TEXT PRIMARY KEY,
  source_sha256   TEXT NOT NULL,               -- the file this was made from
  kind            TEXT NOT NULL CHECK (kind IN ('REFLOW_EPUB','SEARCH_TEXT','PDF_COVER')),
  pipeline        TEXT NOT NULL,               -- e.g. 'reflow/3'
  options_hash    TEXT NOT NULL DEFAULT '',
  storage_key     TEXT NOT NULL,               -- path under /data/derived
  size            INTEGER NOT NULL,
  report          TEXT,                        -- JSON: confidence, pages kept as images, warnings
  created_at      TEXT NOT NULL,
  last_used_at    TEXT NOT NULL,
  UNIQUE (source_sha256, kind, pipeline, options_hash)
);

-- Local copies of source files.
CREATE TABLE blobs (
  sha256       TEXT PRIMARY KEY,
  size         INTEGER NOT NULL,
  created_at   TEXT NOT NULL,
  last_used_at TEXT NOT NULL,
  pinned       INTEGER NOT NULL DEFAULT 0
);

-- ───────────────────────── user-owned reading state ─────────────────────────

CREATE TABLE book_state (
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  book_id    TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  status     TEXT NOT NULL DEFAULT 'UNREAD' CHECK (status IN ('UNREAD','READING','FINISHED','SET_ASIDE')),
  rating     INTEGER CHECK (rating BETWEEN 1 AND 10),
  review     TEXT,
  started_at TEXT,
  finished_at TEXT,
  PRIMARY KEY (user_id, book_id)
);

-- One current position per user, book and form (the original file or a reflow artifact).
CREATE TABLE progress (
  user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  book_id      TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  form         TEXT NOT NULL CHECK (form IN ('ORIGINAL','REFLOW')),
  locator      TEXT NOT NULL,                  -- Readium Locator JSON
  total_progression REAL NOT NULL,             -- 0..1, denormalised for shelves
  version      INTEGER NOT NULL,               -- compare-and-swap counter
  device_label TEXT,
  updated_at   TEXT NOT NULL,
  PRIMARY KEY (user_id, book_id, form)
);

CREATE TABLE annotations (
  id          TEXT PRIMARY KEY,                -- client-generated UUID, stable across devices
  user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  book_id     TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  form        TEXT NOT NULL CHECK (form IN ('ORIGINAL','REFLOW')),
  kind        TEXT NOT NULL CHECK (kind IN ('HIGHLIGHT','NOTE','BOOKMARK')),
  locator     TEXT NOT NULL,                   -- Readium Locator JSON, with text.before/highlight/after
  content_stamp TEXT,                          -- sha256 or artifact key the anchor was made against
  color       TEXT,
  note        TEXT,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL,
  deleted_at  TEXT                             -- tombstone; rows are not removed, so deletes sync
);
CREATE INDEX annotations_book ON annotations(user_id, book_id);

CREATE TABLE reading_sessions (
  id          TEXT PRIMARY KEY,
  user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  book_id     TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  started_at  TEXT NOT NULL,
  ended_at    TEXT NOT NULL,
  active_seconds INTEGER NOT NULL,             -- foreground time only
  from_progression REAL,
  to_progression   REAL,
  device_label TEXT
);
CREATE INDEX sessions_user_time ON reading_sessions(user_id, started_at);

-- The reader's own groupings. Never touched by a scan.
CREATE TABLE collections (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name       TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE (user_id, name)
);
CREATE TABLE collection_books (
  collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
  book_id       TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  position      INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (collection_id, book_id)
);

-- Reading appearance: defaults per user, optional per-book override. App appearance is separate.
CREATE TABLE reader_preferences (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  book_id TEXT NOT NULL DEFAULT '',            -- '' = the user's defaults
  prefs   TEXT NOT NULL,                       -- JSON, versioned
  updated_at TEXT NOT NULL,
  PRIMARY KEY (user_id, book_id)
);
CREATE TABLE app_preferences (
  user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  prefs   TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

-- ───────────────────────── WebDAV sync store ─────────────────────────

-- Opaque documents written by a sync client such as Aethoria. Stored, not interpreted (A15, level 2).
CREATE TABLE dav_documents (
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  collection TEXT NOT NULL,                    -- one folder level
  name       TEXT NOT NULL,                    -- e.g. book-<sha256>.json
  etag       TEXT NOT NULL,                    -- strong: sha256 of body
  body       BLOB NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (user_id, collection, name)
);

-- ───────────────────────── jobs and audit ─────────────────────────

CREATE TABLE jobs (
  id          TEXT PRIMARY KEY,
  kind        TEXT NOT NULL CHECK (kind IN ('SCAN','HYDRATE','REFLOW','INDEX_TEXT','COVER')),
  subject     TEXT NOT NULL,                   -- book id, file id or source id
  state       TEXT NOT NULL CHECK (state IN ('QUEUED','RUNNING','DONE','FAILED','CANCELLED')),
  priority    INTEGER NOT NULL DEFAULT 0,
  progress    REAL,
  detail      TEXT,
  created_at  TEXT NOT NULL,
  started_at  TEXT,
  finished_at TEXT
);
CREATE INDEX jobs_state ON jobs(state, priority, created_at);

-- Owner-visible record of anything that changes durable state outside reading.
CREATE TABLE audit_log (
  id       TEXT PRIMARY KEY,
  at       TEXT NOT NULL,
  actor    TEXT NOT NULL,                      -- user id or 'system' or credential label
  action   TEXT NOT NULL,                      -- 'scan.accept_shrink', 'book.hide', 'credential.revoke', ...
  subject  TEXT,
  detail   TEXT
);

-- ───────────────────────── search ─────────────────────────

-- Metadata search in M3; book text added in M9 as a second table.
CREATE VIRTUAL TABLE book_search USING fts5 (
  book_id UNINDEXED, title, subtitle, people, series, subjects, description,
  tokenize = 'unicode61 remove_diacritics 2'
);
