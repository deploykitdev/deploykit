CREATE TABLE servers_new (
	id                    TEXT PRIMARY KEY CHECK (id GLOB 'srv_*' AND length(id) = 30),
	organization_id       TEXT NOT NULL REFERENCES organizations (id) CHECK (organization_id GLOB 'org_*' AND length(organization_id) = 30),
	connection_id         TEXT CHECK (connection_id GLOB 'conn_*' AND length(connection_id) = 31),
	name                  TEXT NOT NULL,
	region                TEXT NOT NULL,
	size                  TEXT NOT NULL,
	status                TEXT NOT NULL CHECK (status IN ('creating', 'starting', 'running', 'ready', 'failed', 'deleting')),
	cloud_id              TEXT NOT NULL,
	ipv4                  TEXT CHECK (ipv4 <> ''),
	ipv6                  TEXT CHECK (ipv6 <> ''),
	problem               TEXT CHECK (json_valid(problem)),
	attempts              INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
	next_attempt_at       TEXT CHECK (next_attempt_at IS strftime('%Y-%m-%dT%H:%M:%fZ', next_attempt_at)),
	ssh_port              INTEGER NOT NULL DEFAULT 0 CHECK (ssh_port BETWEEN 0 AND 65535),
	listen_port           INTEGER NOT NULL DEFAULT 0 CHECK (listen_port BETWEEN 0 AND 65535),
	agent_version         TEXT NOT NULL DEFAULT '',
	connected_at          TEXT CHECK (connected_at IS strftime('%Y-%m-%dT%H:%M:%fZ', connected_at)),
	via                   TEXT NOT NULL DEFAULT '' CHECK (via IN ('', 'direct', 'ssh', 'listen')),
	carriers              TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(carriers) AND json_type(carriers) = 'array'),
	agent_key             TEXT CHECK (agent_key <> ''),
	agent_pins            TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(agent_pins) AND json_type(agent_pins) = 'array'),
	join_nonce            BLOB CHECK (length(join_nonce) > 0),
	join_expires_at       TEXT CHECK (join_expires_at IS strftime('%Y-%m-%dT%H:%M:%fZ', join_expires_at)),
	ssh_host_key          TEXT NOT NULL DEFAULT '',
	ssh_host_key_verified INTEGER NOT NULL DEFAULT 0 CHECK (ssh_host_key_verified IN (0, 1)),
	ssh_host_key_id       TEXT NOT NULL DEFAULT '',
	created_at            TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	updated_at            TEXT NOT NULL CHECK (updated_at IS strftime('%Y-%m-%dT%H:%M:%fZ', updated_at)),
	UNIQUE (organization_id, name),
	UNIQUE (organization_id, id),
	FOREIGN KEY (organization_id, connection_id) REFERENCES connections (organization_id, id),
	CHECK ((status = 'failed') = (problem IS NOT NULL))
) STRICT;

INSERT INTO servers_new (id, organization_id, connection_id, name, region, size, status, cloud_id, ipv4, ipv6, problem, attempts, next_attempt_at, created_at, updated_at)
SELECT id, organization_id, connection_id, name, region, size, status, cloud_id, ipv4, ipv6, problem, attempts, next_attempt_at, created_at, updated_at
FROM servers;

DROP TABLE servers;
ALTER TABLE servers_new RENAME TO servers;

CREATE INDEX servers_connection_id ON servers (connection_id, organization_id);
CREATE INDEX servers_status ON servers (status);
CREATE UNIQUE INDEX servers_agent_key ON servers (agent_key) WHERE agent_key IS NOT NULL;
