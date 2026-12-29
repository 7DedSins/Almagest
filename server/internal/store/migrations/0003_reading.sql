-- What a scan has already opened. The runner records this file as version "0003_reading".

-- read_version is empty until Almagest has opened the file and looked inside, and again after the file changed.
-- After that it is the number of the reader that did it, for example 1. When a new version of Almagest can read more from an EPUB, its reader
-- gets the number 2, and every EPUB with a smaller number is opened once more.
ALTER TABLE files ADD COLUMN read_version INTEGER;

-- quick_hash is a fingerprint of the first and the last 64 KB and the size. It is empty until the file was opened. When a file is renamed, the same
-- fingerprint is at another path, and the book goes there. The sha256 of the whole file is surer, but nobody reads whole books in a scan.
ALTER TABLE files ADD COLUMN quick_hash TEXT;
CREATE INDEX files_quick_hash ON files(quick_hash);
