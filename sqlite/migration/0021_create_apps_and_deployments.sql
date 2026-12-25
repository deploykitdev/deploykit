CREATE TABLE apps (
	id              TEXT PRIMARY KEY CHECK (id GLOB 'app_*' AND length(id) = 30),
	organization_id TEXT NOT NULL REFERENCES organizations (id) CHECK (organization_id GLOB 'org_*' AND length(organization_id) = 30),
	server_id       TEXT NOT NULL CHECK (server_id GLOB 'srv_*' AND length(server_id) = 30),
	name            TEXT NOT NULL,
	template        TEXT NOT NULL,
	want            TEXT NOT NULL CHECK (want IN ('running', 'stopped', 'removed')),
	delete_volumes  INTEGER NOT NULL CHECK (delete_volumes IN (0, 1)),
	state           TEXT CHECK (json_valid(state)),
	created_at      TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	updated_at      TEXT NOT NULL CHECK (updated_at IS strftime('%Y-%m-%dT%H:%M:%fZ', updated_at)),
	UNIQUE (organization_id, name),
	UNIQUE (server_id, id),
	FOREIGN KEY (organization_id, server_id) REFERENCES servers (organization_id, id),
	CHECK (delete_volumes = 0 OR want = 'removed')
) STRICT;

CREATE INDEX apps_server_id ON apps (server_id, organization_id);

CREATE TABLE app_addresses (
	server_id TEXT NOT NULL CHECK (server_id GLOB 'srv_*' AND length(server_id) = 30),
	address   TEXT NOT NULL CHECK (address GLOB 'tcp/*' OR address GLOB 'udp/*' OR address GLOB 'proxy/*'),
	app_id    TEXT NOT NULL CHECK (app_id GLOB 'app_*' AND length(app_id) = 30),
	PRIMARY KEY (server_id, address),
	FOREIGN KEY (server_id, app_id) REFERENCES apps (server_id, id) ON DELETE CASCADE
) STRICT;

CREATE INDEX app_addresses_app_id ON app_addresses (app_id, server_id);

CREATE TABLE deployments (
	id          TEXT PRIMARY KEY CHECK (id GLOB 'dep_*' AND length(id) = 30),
	app_id      TEXT NOT NULL REFERENCES apps (id) ON DELETE CASCADE CHECK (app_id GLOB 'app_*' AND length(app_id) = 30),
	number      INTEGER NOT NULL CHECK (number > 0),
	version     TEXT NOT NULL,
	domains     TEXT NOT NULL CHECK (json_valid(domains) AND json_type(domains) = 'array'),
	ports       TEXT NOT NULL CHECK (json_valid(ports) AND json_type(ports) = 'array'),
	rollback_to TEXT CHECK (rollback_to GLOB 'dep_*' AND length(rollback_to) = 30),
	created_by  TEXT REFERENCES users (id) ON DELETE SET NULL CHECK (created_by GLOB 'user_*' AND length(created_by) = 31),
	status      TEXT NOT NULL CHECK (status IN ('in_progress', 'succeeded', 'failed', 'superseded')),
	problem     TEXT CHECK (json_valid(problem)),
	created_at  TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	ended_at    TEXT CHECK (ended_at IS strftime('%Y-%m-%dT%H:%M:%fZ', ended_at)),
	plan_key_id TEXT CHECK (length(plan_key_id) = 16 AND plan_key_id NOT GLOB '*[^0-9a-f]*'),
	plan        BLOB,
	UNIQUE (app_id, number),
	UNIQUE (app_id, id),
	FOREIGN KEY (app_id, rollback_to) REFERENCES deployments (app_id, id),
	CHECK ((status = 'in_progress') = (ended_at IS NULL)),
	CHECK (problem IS NULL OR status = 'failed'),
	CHECK ((plan IS NULL) = (plan_key_id IS NULL))
) STRICT;

CREATE INDEX deployments_rollback_to ON deployments (rollback_to, app_id);
CREATE INDEX deployments_created_by ON deployments (created_by);
