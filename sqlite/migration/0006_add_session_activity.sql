CREATE TABLE sessions_new (
	id         TEXT PRIMARY KEY CHECK (id GLOB 'sess_*' AND length(id) = 31),
	user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE CHECK (user_id GLOB 'user_*' AND length(user_id) = 31),
	token_hash TEXT NOT NULL UNIQUE,
	client     TEXT NOT NULL,
	user_agent TEXT NOT NULL,
	created_at TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	active_at  TEXT NOT NULL CHECK (active_at IS strftime('%Y-%m-%dT%H:%M:%fZ', active_at)),
	expires_at TEXT NOT NULL CHECK (expires_at IS strftime('%Y-%m-%dT%H:%M:%fZ', expires_at))
) STRICT;

INSERT INTO sessions_new (id, user_id, token_hash, client, user_agent, created_at, active_at, expires_at)
SELECT id, user_id, token_hash, '', '', created_at, created_at, expires_at FROM sessions;

DROP TABLE sessions;
ALTER TABLE sessions_new RENAME TO sessions;

CREATE INDEX sessions_user_id ON sessions (user_id);
