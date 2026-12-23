-- NOCASE folds ASCII letters only, so Jo@example.com and jo@example.com
-- collide; every comparison on email, the UNIQUE index included, uses it.
CREATE TABLE users (
	id         TEXT PRIMARY KEY CHECK (id GLOB 'user_*' AND length(id) = 31),
	name       TEXT NOT NULL,
	email      TEXT NOT NULL UNIQUE COLLATE NOCASE,
	created_at TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	updated_at TEXT NOT NULL CHECK (updated_at IS strftime('%Y-%m-%dT%H:%M:%fZ', updated_at))
) STRICT;
