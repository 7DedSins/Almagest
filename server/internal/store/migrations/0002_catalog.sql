-- The wider catalog. The runner records this file as version "0002_catalog".

-- 0001 made a files table that accepts only "EPUB" and "PDF". SQLite cannot remove such a rule
-- from a table, so these three tables are removed and made again in a new shape.
-- They are empty in every database: no version of Almagest wrote rows to them.
-- The other tables of 0001 stay. book_people, for example, still points to a table named books.
DROP TABLE files;
DROP TABLE books;
DROP TABLE sources;

-- Three things are the same in every table below:
-- "id TEXT PRIMARY KEY": the id names one row, and two rows cannot have the same id.
-- "REFERENCES libraries(id)": the value must be the id of an existing row in libraries. SQLite refuses anything else.
-- "STRICT": a number column accepts only numbers, and an id cannot be left out. Without it, SQLite allows both mistakes.

-- Where the books are.

-- libraries is what a reader sees as one collection, for example "Novels". kind is "EBOOK" or "AUDIOBOOK".
-- Lists that can grow, such as kind, driver and format, are checked in Go and have no CHECK here,
-- because a CHECK can only be changed by making the table again.
CREATE TABLE libraries (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    created_at TEXT NOT NULL
) STRICT;

-- sources is one place with files. A library can have several, for example a disk and a NAS.
-- settings is JSON for the driver, for example {"root":"/library"}. It never holds a password.
-- state is "OK", "DEGRADED", "UNREACHABLE", "STALE", or "NEVER_SCANNED".
-- last_file_count is the number the shrink guard compares with the next walk.
CREATE TABLE sources (
    id TEXT PRIMARY KEY,
    library_id TEXT NOT NULL REFERENCES libraries(id),
    driver TEXT NOT NULL,
    display_name TEXT NOT NULL,
    settings TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(settings)),
    state TEXT NOT NULL CHECK (state IN ('OK', 'DEGRADED', 'UNREACHABLE', 'STALE', 'NEVER_SCANNED')),
    state_detail TEXT,
    last_good_scan_at TEXT,
    last_file_count INTEGER
) STRICT;

-- source_logins will hold the encrypted login of a source such as WebDAV. Nothing writes to it yet.
-- "ON DELETE CASCADE": when the source row is deleted, SQLite deletes its login row too.
CREATE TABLE source_logins (
    source_id TEXT PRIMARY KEY REFERENCES sources(id) ON DELETE CASCADE,
    sealed BLOB NOT NULL,
    key_id TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;

-- files is one file that a scan saw. The scanner owns these rows.
-- path is "Herbert/Dune.epub", written by EncodePath, so it is always valid text.
-- change_tag is the version mark of the storage, for example an ETag. A new tag means the file changed.
-- mtime is empty when the storage has no time. sha256 is empty until the whole file was read once.
-- koreader_hash is the short fingerprint KOReader uses. duration_seconds is only for audio, for example 1800.5.
-- presence is "PRESENT", "ABSENT_ONCE", or "MISSING". A missing file keeps its row.
CREATE TABLE files (
    id TEXT PRIMARY KEY,
    source_id TEXT NOT NULL REFERENCES sources(id),
    path TEXT NOT NULL,
    size INTEGER NOT NULL,
    mtime TEXT,
    change_tag TEXT NOT NULL,
    format TEXT NOT NULL,
    sha256 TEXT,
    koreader_hash TEXT,
    duration_seconds REAL CHECK (duration_seconds >= 0),
    presence TEXT NOT NULL CHECK (presence IN ('PRESENT', 'ABSENT_ONCE', 'MISSING')),
    first_seen_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    meta_error TEXT,
    UNIQUE (source_id, path)
) STRICT;

-- What the reader sees.

-- books is one title, for example "Dune". cover_key, cover_palette, and cover_thumbhash are filled when a cover is read.
-- locked_fields and hidden_at belong to the owner, and a scan does not overwrite them.
-- locked_fields holds column names with a space between them: "title publisher" after the owner edited those two.
-- hidden_at hides the book and does not delete the row.
CREATE TABLE books (
    id TEXT PRIMARY KEY,
    library_id TEXT NOT NULL REFERENCES libraries(id),
    title TEXT NOT NULL,
    sort_title TEXT NOT NULL,
    subtitle TEXT,
    description TEXT,
    language TEXT,
    publisher TEXT,
    published TEXT,
    identifiers TEXT,
    cover_key TEXT,
    cover_palette TEXT,
    cover_thumbhash TEXT,
    added_at TEXT NOT NULL,
    locked_fields TEXT NOT NULL DEFAULT '',
    hidden_at TEXT
) STRICT;

-- editions is one readable form of a book. "Dune" can have two rows here: its EPUB and its PDF.
-- page_count is here and not in books, because those two have different page numbers.
CREATE TABLE editions (
    id TEXT PRIMARY KEY,
    book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    format TEXT NOT NULL,
    page_count INTEGER,
    added_at TEXT NOT NULL
) STRICT;

-- edition_files says which files make up an edition. An EPUB has one row with position 1.
-- An audiobook of 30 MP3 files has the positions 1 to 30.
-- Two files may share a position: they are copies of the same part in two sources.
-- A total length must therefore count each position once.
CREATE TABLE edition_files (
    file_id TEXT PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
    edition_id TEXT NOT NULL REFERENCES editions(id) ON DELETE CASCADE,
    position INTEGER NOT NULL DEFAULT 1 CHECK (position >= 1)
) STRICT;

-- chapters is one chapter start inside an audio file: position 2, "The Desert", 754.5 seconds.
-- The end is not stored. A chapter ends where the next one starts, which can be many files later.
CREATE TABLE chapters (
    file_id TEXT NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK (position >= 1),
    title TEXT NOT NULL,
    start_seconds REAL NOT NULL CHECK (start_seconds >= 0),
    PRIMARY KEY (file_id, position)
) STRICT;

-- What belongs to one reader. A scan never writes here.
-- Deleting a user deletes that user's rows. The links to editions and books have no
-- ON DELETE CASCADE on purpose: SQLite then refuses to delete a book that somebody is reading.

-- progress is one saved place. The key has three parts, so the EPUB and the PDF of a book each keep their own place.
-- form is "ORIGINAL" for the file itself or "CONVERTED" for an EPUB made from it.
-- locator is the exact place as JSON. For audio it holds the id of a files row and a time such as "t=33.25".
-- total_progression is 0.25 after a quarter of the book. version goes up by 1 with each save, to notice two devices saving at once.
-- content_stamp is the sha256 of the file the place was made in.
CREATE TABLE progress (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    edition_id TEXT NOT NULL REFERENCES editions(id),
    form TEXT NOT NULL CHECK (form IN ('ORIGINAL', 'CONVERTED')),
    locator TEXT NOT NULL CHECK (json_valid(locator)),
    total_progression REAL NOT NULL CHECK (total_progression BETWEEN 0 AND 1),
    version INTEGER NOT NULL CHECK (version >= 1),
    content_stamp TEXT,
    device_label TEXT,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (user_id, edition_id, form)
) STRICT;

-- book_state is what one reader says about a whole book. favorited_at is empty when it is not a favourite.
CREATE TABLE book_state (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id TEXT NOT NULL REFERENCES books(id),
    status TEXT NOT NULL DEFAULT 'UNREAD' CHECK (status IN ('UNREAD', 'READING', 'FINISHED', 'SET_ASIDE')),
    favorited_at TEXT,
    started_at TEXT,
    finished_at TEXT,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (user_id, book_id)
) STRICT;

-- An index is like the one at the back of a book: SQLite finds the rows without reading the whole table.
-- edition_files_part also gives the parts of an audiobook in the right order.
CREATE INDEX sources_library ON sources(library_id);
CREATE INDEX books_library ON books(library_id);
CREATE INDEX editions_book ON editions(book_id);
CREATE INDEX files_sha ON files(sha256);
CREATE INDEX edition_files_part ON edition_files(edition_id, position);
CREATE INDEX progress_edition ON progress(edition_id);
CREATE INDEX book_state_book ON book_state(book_id);
