-- Sorting by folders. The runner records this file as version "0008_folders".

-- from_file is JSON with what the book itself says, for example {"title":"one_two","people":[...],"series":[...]}. What people see is made from it.
-- A NULL value means that the book predates this saved copy of its metadata.
ALTER TABLE books ADD COLUMN from_file TEXT;
ALTER TABLE libraries ADD COLUMN sort_by TEXT NOT NULL DEFAULT 'FOLDERS' CHECK (sort_by IN ('FOLDERS', 'BOOKS'));
ALTER TABLE people ADD COLUMN name_key TEXT;
CREATE INDEX people_name_key ON people(name_key);
CREATE INDEX book_people_person ON book_people(person_id, book_id);

CREATE TABLE library_folders (
    id TEXT PRIMARY KEY,
    source_id TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    parent_id TEXT REFERENCES library_folders(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    name TEXT NOT NULL,
    sort_name TEXT NOT NULL,
    -- The automatic series for this folder is NULL when its books use file metadata.
    series_id TEXT REFERENCES series(id),
    UNIQUE (source_id, path)
) STRICT;
CREATE INDEX library_folders_parent ON library_folders(parent_id);

-- Existing files have no folder id until the catalog has made their folders.
ALTER TABLE files ADD COLUMN folder_id TEXT REFERENCES library_folders(id);
CREATE INDEX files_library_folder ON files(folder_id);
CREATE INDEX books_library_id ON books(library_id, id);

CREATE TABLE catalog_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
) STRICT;
