-- What a scan has already opened. The runner records this file as version "0003_reading".

-- read_version is empty until Almagest has opened the file and looked inside, and again after the file changed.
-- After that it is the number of the reader that did it, for example 1. When a new version of Almagest can read more from an EPUB, its reader
-- gets the number 2, and every EPUB with a smaller number is opened once more.
ALTER TABLE files ADD COLUMN read_version INTEGER;
