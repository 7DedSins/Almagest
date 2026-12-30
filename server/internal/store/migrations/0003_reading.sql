-- What a scan has already opened. The runner records this file as version "0003_reading".

-- read_version is empty until Almagest has opened the file and looked inside, and again after the file changed.
-- After that it is the number of the reader that did it, for example 1. When a new version of Almagest can read more from an EPUB, its reader
-- gets the number 2, and every EPUB with a smaller number is opened once more.
ALTER TABLE files ADD COLUMN read_version INTEGER;

-- quick_hash is a fingerprint of the first and the last 64 KB and the size. It is empty until the file was opened. When a file is renamed, the same
-- fingerprint is at another path, and the book goes there. The sha256 of the whole file is surer, but nobody reads whole books in a scan.
ALTER TABLE files ADD COLUMN quick_hash TEXT;
CREATE INDEX files_quick_hash ON files(quick_hash);

-- cover_ratio is width divided by height. cover_from is BOOK for a picture inside the book, FOLDER for one beside it, or empty without a cover.
ALTER TABLE books ADD COLUMN cover_ratio REAL;
ALTER TABLE books ADD COLUMN cover_from TEXT;

-- folder_covers keeps one choice for each folder. The encoded folder ends in a slash, like "Herbert/Dune/". The library folder itself is "".
-- name is the encoded file name, for example "cover.jpg". read_version is empty until the picture is read, and again after it changes.
-- The four cover values are empty when the picture cannot be used.
CREATE TABLE folder_covers (
    source_id TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    folder TEXT NOT NULL,
    name TEXT NOT NULL,
    change_tag TEXT NOT NULL,
    read_version INTEGER,
    cover_key TEXT,
    cover_palette TEXT,
    cover_thumbhash TEXT,
    cover_ratio REAL,
    PRIMARY KEY (source_id, folder)
) STRICT;
