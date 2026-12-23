CREATE TABLE access_tokens (
	id          TEXT PRIMARY KEY CHECK (id GLOB 'tok_*' AND length(id) = 30),
	user_id     TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE CHECK (user_id GLOB 'user_*' AND length(user_id) = 31),
	secret_hash TEXT NOT NULL UNIQUE,
	name        TEXT NOT NULL,
	hint        TEXT NOT NULL,
	created_at  TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	used_at     TEXT CHECK (used_at IS strftime('%Y-%m-%dT%H:%M:%fZ', used_at)),
	expires_at  TEXT CHECK (expires_at IS strftime('%Y-%m-%dT%H:%M:%fZ', expires_at))
) STRICT;

CREATE INDEX access_tokens_user_id ON access_tokens (user_id);
