CREATE TABLE device_logins (
	id          TEXT PRIMARY KEY CHECK (id GLOB 'devlogin_*' AND length(id) = 35),
	secret_hash TEXT NOT NULL UNIQUE,
	code_hash   TEXT NOT NULL UNIQUE,
	name        TEXT NOT NULL,
	client      TEXT NOT NULL,
	approved_by TEXT REFERENCES users (id) ON DELETE CASCADE CHECK (approved_by GLOB 'user_*' AND length(approved_by) = 31),
	created_at  TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	expires_at  TEXT NOT NULL CHECK (expires_at IS strftime('%Y-%m-%dT%H:%M:%fZ', expires_at))
) STRICT;

CREATE INDEX device_logins_approved_by ON device_logins (approved_by);
CREATE INDEX device_logins_expires_at ON device_logins (expires_at);
