CREATE TABLE organizations (
	id         TEXT PRIMARY KEY CHECK (id GLOB 'org_*' AND length(id) = 30),
	name       TEXT NOT NULL,
	type       TEXT NOT NULL CHECK (type IN ('personal', 'shared')),
	created_at TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	updated_at TEXT NOT NULL CHECK (updated_at IS strftime('%Y-%m-%dT%H:%M:%fZ', updated_at))
) STRICT;

CREATE TABLE members (
	id              TEXT PRIMARY KEY CHECK (id GLOB 'mem_*' AND length(id) = 30),
	organization_id TEXT NOT NULL REFERENCES organizations (id) ON DELETE CASCADE CHECK (organization_id GLOB 'org_*' AND length(organization_id) = 30),
	user_id         TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE CHECK (user_id GLOB 'user_*' AND length(user_id) = 31),
	role            TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
	created_at      TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	updated_at      TEXT NOT NULL CHECK (updated_at IS strftime('%Y-%m-%dT%H:%M:%fZ', updated_at)),
	UNIQUE (organization_id, user_id)
) STRICT;

CREATE INDEX members_user_id ON members (user_id);
