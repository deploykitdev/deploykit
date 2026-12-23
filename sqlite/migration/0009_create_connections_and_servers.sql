CREATE TABLE connections (
	id                 TEXT PRIMARY KEY CHECK (id GLOB 'conn_*' AND length(id) = 31),
	organization_id    TEXT NOT NULL REFERENCES organizations (id) ON DELETE CASCADE CHECK (organization_id GLOB 'org_*' AND length(organization_id) = 30),
	provider           TEXT NOT NULL,
	name               TEXT NOT NULL,
	credentials        BLOB NOT NULL,
	credentials_key_id TEXT NOT NULL CHECK (length(credentials_key_id) = 16 AND credentials_key_id NOT GLOB '*[^0-9a-f]*'),
	created_at         TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	updated_at         TEXT NOT NULL CHECK (updated_at IS strftime('%Y-%m-%dT%H:%M:%fZ', updated_at)),
	UNIQUE (organization_id, id)
) STRICT;

-- Nothing cascades to servers: deleting what they belong to must not
-- forget a server its provider still bills for.
CREATE TABLE servers (
	id              TEXT PRIMARY KEY CHECK (id GLOB 'srv_*' AND length(id) = 30),
	organization_id TEXT NOT NULL REFERENCES organizations (id) CHECK (organization_id GLOB 'org_*' AND length(organization_id) = 30),
	connection_id   TEXT NOT NULL CHECK (connection_id GLOB 'conn_*' AND length(connection_id) = 31),
	name            TEXT NOT NULL,
	region          TEXT NOT NULL,
	size            TEXT NOT NULL,
	status          TEXT NOT NULL CHECK (status IN ('creating', 'starting', 'running', 'failed', 'deleting')),
	cloud_id        TEXT NOT NULL,
	ipv4            TEXT CHECK (ipv4 <> ''),
	ipv6            TEXT CHECK (ipv6 <> ''),
	problem         TEXT CHECK (json_valid(problem)),
	created_at      TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	updated_at      TEXT NOT NULL CHECK (updated_at IS strftime('%Y-%m-%dT%H:%M:%fZ', updated_at)),
	UNIQUE (organization_id, name),
	FOREIGN KEY (organization_id, connection_id) REFERENCES connections (organization_id, id),
	CHECK ((status = 'failed') = (problem IS NOT NULL))
) STRICT;

CREATE INDEX servers_connection_id ON servers (connection_id, organization_id);
CREATE INDEX servers_status ON servers (status);
