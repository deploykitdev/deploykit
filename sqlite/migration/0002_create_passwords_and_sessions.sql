CREATE TABLE passwords (
	user_id    TEXT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE CHECK (user_id GLOB 'user_*' AND length(user_id) = 31),
	hash       TEXT NOT NULL,
	updated_at TEXT NOT NULL CHECK (updated_at IS strftime('%Y-%m-%dT%H:%M:%fZ', updated_at))
) STRICT;

CREATE TABLE sessions (
	id         TEXT PRIMARY KEY CHECK (id GLOB 'sess_*' AND length(id) = 31),
	user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE CHECK (user_id GLOB 'user_*' AND length(user_id) = 31),
	token_hash TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	expires_at TEXT NOT NULL CHECK (expires_at IS strftime('%Y-%m-%dT%H:%M:%fZ', expires_at))
) STRICT;

CREATE INDEX sessions_user_id ON sessions (user_id);
