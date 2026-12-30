-- Browse and search. The runner records this file as version "0005_browse".

-- These indexes let a page start at the last title, time or name of the page before it.
CREATE INDEX books_library_title ON books(library_id, sort_title COLLATE NOCASE, id);
CREATE INDEX books_title ON books(sort_title COLLATE NOCASE, id);
CREATE INDEX books_added ON books(added_at, id);
CREATE INDEX books_library_added ON books(library_id, added_at, id);
CREATE INDEX authors_name ON people(sort_name COLLATE NOCASE, id);
CREATE INDEX series_name ON series(name COLLATE NOCASE, id);

-- The links normally look up a book's names. These indexes go the other way.
CREATE INDEX author_books ON book_people(person_id, book_id) WHERE role = 'author';
CREATE INDEX series_books ON book_series(series_id, book_id);
-- The first expression puts unknown book numbers last. The second gives those books the same sorting number.
CREATE INDEX series_books_position ON book_series(series_id, (position IS NULL), COALESCE(position, 0));

-- search_docs holds the text of each searchable item. Its integer id stays the same when SQLite copies the database.
-- kind is "BOOK", "PERSON", or "SERIES". A person or series only has a title.
CREATE TABLE search_docs (
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,
    item_id TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    subtitle TEXT NOT NULL DEFAULT '',
    people TEXT NOT NULL DEFAULT '',
    series TEXT NOT NULL DEFAULT '',
    UNIQUE (kind, item_id)
) STRICT;

-- book_search indexes the text. It reads the original values from search_docs.
CREATE VIRTUAL TABLE book_search USING fts5(
    title, subtitle, people, series,
    content='search_docs', content_rowid='id', tokenize="unicode61 remove_diacritics 2"
);

-- Removing old words needs the old text and the special command "delete".
CREATE TRIGGER search_docs_insert AFTER INSERT ON search_docs BEGIN
    INSERT INTO book_search(rowid, title, subtitle, people, series)
    VALUES (new.id, new.title, new.subtitle, new.people, new.series);
END;

CREATE TRIGGER search_docs_delete AFTER DELETE ON search_docs BEGIN
    INSERT INTO book_search(book_search, rowid, title, subtitle, people, series)
    VALUES ('delete', old.id, old.title, old.subtitle, old.people, old.series);
END;

CREATE TRIGGER search_docs_update AFTER UPDATE ON search_docs BEGIN
    INSERT INTO book_search(book_search, rowid, title, subtitle, people, series)
    VALUES ('delete', old.id, old.title, old.subtitle, old.people, old.series);
    INSERT INTO book_search(rowid, title, subtitle, people, series)
    VALUES (new.id, new.title, new.subtitle, new.people, new.series);
END;

-- A person or series keeps its original name. Go refreshes a book's text after saving its lists.
CREATE TRIGGER people_search_insert AFTER INSERT ON people BEGIN
    INSERT INTO search_docs(kind, item_id, title) VALUES ('PERSON', new.id, new.name);
END;

CREATE TRIGGER series_search_insert AFTER INSERT ON series BEGIN
    INSERT INTO search_docs(kind, item_id, title) VALUES ('SERIES', new.id, new.name);
END;

CREATE TRIGGER books_search_delete AFTER DELETE ON books BEGIN
    DELETE FROM search_docs WHERE kind = 'BOOK' AND item_id = old.id;
END;

-- Books already in the catalog get their saved names in order, with one space between each name.
INSERT INTO search_docs(kind, item_id, title, subtitle, people, series)
SELECT 'BOOK', b.id, b.title, COALESCE(b.subtitle, ''),
    COALESCE((SELECT group_concat(name, ' ') FROM (
        SELECT p.name FROM book_people bp JOIN people p ON p.id = bp.person_id
        WHERE bp.book_id = b.id ORDER BY bp.position, bp.rowid)), ''),
    COALESCE((SELECT group_concat(name, ' ') FROM (
        SELECT s.name FROM book_series bs JOIN series s ON s.id = bs.series_id
        WHERE bs.book_id = b.id ORDER BY bs.rowid)), '')
FROM books b;

INSERT INTO search_docs(kind, item_id, title) SELECT 'PERSON', id, name FROM people;
INSERT INTO search_docs(kind, item_id, title) SELECT 'SERIES', id, name FROM series;
