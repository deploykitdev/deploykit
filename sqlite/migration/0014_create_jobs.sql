CREATE TABLE jobs (
	id              TEXT PRIMARY KEY CHECK (id GLOB 'job_*' AND length(id) = 30),
	organization_id TEXT NOT NULL REFERENCES organizations (id) ON DELETE CASCADE CHECK (organization_id GLOB 'org_*' AND length(organization_id) = 30),
	server_id       TEXT NOT NULL CHECK (server_id GLOB 'srv_*' AND length(server_id) = 30),
	argv            TEXT NOT NULL CHECK (json_valid(argv) AND json_type(argv) = 'array'),
	state           TEXT NOT NULL CHECK (state IN ('running', 'succeeded', 'failed', 'cancelled', 'lost')),
	exit_code       INTEGER,
	agent_key       TEXT NOT NULL DEFAULT '',
	started         INTEGER NOT NULL DEFAULT 0 CHECK (started IN (0, 1)),
	output_len      INTEGER NOT NULL DEFAULT 0 CHECK (output_len >= 0),
	created_at      TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	ended_at        TEXT CHECK (ended_at IS strftime('%Y-%m-%dT%H:%M:%fZ', ended_at)),
	FOREIGN KEY (organization_id, server_id) REFERENCES servers (organization_id, id) ON DELETE CASCADE
) STRICT;

CREATE INDEX jobs_organization_id ON jobs (organization_id, server_id);
CREATE INDEX jobs_running ON jobs (id) WHERE state = 'running';
