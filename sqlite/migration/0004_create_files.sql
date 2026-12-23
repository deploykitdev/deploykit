-- A file belongs to its store, public or private, so a public store
-- can't serve a private file under the same key. data comes last, so
-- reading the other columns never reads the file.
CREATE TABLE files (
	store        TEXT NOT NULL CHECK (store IN ('public', 'private')),
	key          TEXT NOT NULL CHECK (length(key) BETWEEN 1 AND 512),
	content_type TEXT NOT NULL,
	created_at   TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	data         BLOB NOT NULL,
	PRIMARY KEY (store, key)
) STRICT;
