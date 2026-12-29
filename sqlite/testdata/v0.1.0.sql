INSERT INTO app_keys VALUES ('0123456789abcdef', '2026-12-20T09:00:00.000Z');

INSERT INTO users (id, name, email, avatar_key, avatar_url, created_at, updated_at) VALUES
	('user_00000000000000000000000001', 'Jo', 'jo@example.com', 'avatars/jo.jpg', '/storage/public/avatars/jo.jpg', '2026-12-20T09:00:00.000Z', '2026-12-20T10:00:00.000Z'),
	('user_00000000000000000000000002', 'Ana', 'ana@example.com', '', '', '2026-12-20T11:00:00.000Z', '2026-12-20T11:00:00.000Z');

INSERT INTO passwords (user_id, hash, updated_at) VALUES
	('user_00000000000000000000000001', '$argon2id$jo', '2026-12-20T09:00:00.000Z'),
	('user_00000000000000000000000002', '$argon2id$ana', '2026-12-20T11:00:00.000Z');

INSERT INTO sessions (id, user_id, token_hash, client, user_agent, created_at, active_at, expires_at, confirmed_at) VALUES
	('sess_00000000000000000000000001', 'user_00000000000000000000000001', 'session-1', '203.0.113.9', 'Firefox', '2026-12-20T09:00:00.000Z', '2026-12-21T09:00:00.000Z', '2027-01-20T09:00:00.000Z', '2026-12-20T09:00:00.000Z'),
	('sess_00000000000000000000000002', 'user_00000000000000000000000002', 'session-2', '', '', '2026-12-20T11:00:00.000Z', '2026-12-20T11:00:00.000Z', '2027-01-19T11:00:00.000Z', NULL);

INSERT INTO access_tokens (id, user_id, secret_hash, name, hint, created_at, used_at, expires_at) VALUES
	('tok_00000000000000000000000001', 'user_00000000000000000000000001', 'token-1', 'CI', 'dkp_…abcd', '2026-12-20T09:00:00.000Z', '2026-12-21T09:00:00.000Z', '2027-03-20T09:00:00.000Z'),
	('tok_00000000000000000000000002', 'user_00000000000000000000000001', 'token-2', 'Forever', 'dkp_…efgh', '2026-12-20T09:00:00.000Z', NULL, NULL);

INSERT INTO files (store, key, content_type, created_at, data) VALUES
	('public', 'avatars/jo.jpg', 'image/jpeg', '2026-12-20T10:00:00.000Z', x'ffd8ff'),
	('private', 'avatars/jo.jpg', 'text/plain', '2026-12-20T10:00:00.000Z', x'');

INSERT INTO organizations (id, name, type, personal_user_id, created_at, updated_at) VALUES
	('org_00000000000000000000000001', 'Acme', 'shared', NULL, '2026-12-20T09:00:00.000Z', '2026-12-20T09:30:00.000Z'),
	('org_00000000000000000000000002', 'Ana', 'personal', 'user_00000000000000000000000002', '2026-12-20T11:00:00.000Z', '2026-12-20T11:00:00.000Z');

INSERT INTO members (id, organization_id, user_id, role, created_at, updated_at) VALUES
	('mem_00000000000000000000000001', 'org_00000000000000000000000001', 'user_00000000000000000000000001', 'owner', '2026-12-20T09:00:00.000Z', '2026-12-20T09:00:00.000Z'),
	('mem_00000000000000000000000002', 'org_00000000000000000000000001', 'user_00000000000000000000000002', 'admin', '2026-12-20T11:00:00.000Z', '2026-12-20T12:00:00.000Z'),
	('mem_00000000000000000000000003', 'org_00000000000000000000000002', 'user_00000000000000000000000002', 'owner', '2026-12-20T11:00:00.000Z', '2026-12-20T11:00:00.000Z');

INSERT INTO connections (id, organization_id, provider, name, credentials, credentials_key_id, created_at, updated_at) VALUES
	('conn_00000000000000000000000001', 'org_00000000000000000000000001', 'hetzner', 'Hetzner', x'0102', '0123456789abcdef', '2026-12-20T09:00:00.000Z', '2026-12-20T09:00:00.000Z'),
	('conn_00000000000000000000000002', 'org_00000000000000000000000002', 'hetzner', 'Hetzner', x'0304', '0123456789abcdef', '2026-12-20T11:00:00.000Z', '2026-12-20T11:00:00.000Z');

INSERT INTO servers (
	id, organization_id, connection_id, name, region, size, status, cloud_id, ipv4, ipv6,
	ssh_port, listen_port, agent_version, failed_agent_version, connected_at, via, carriers, agent_key, agent_pins, ssh_host_key, created_at, updated_at
) VALUES (
	'srv_00000000000000000000000010', 'org_00000000000000000000000001', 'conn_00000000000000000000000001', 'web-1', 'fsn1', 'cx22', 'ready', '4711', '203.0.113.7', '2001:db8::1',
	22, 7443, '0.1.0', '0.1.1', '2026-12-20T09:05:00.000Z', 'direct', '[{"carrier":"direct","available":true}]', 'ssh-ed25519 A', '["0123456789abcdef"]', 'ssh-ed25519 H', '2026-12-20T09:00:00.000Z', '2026-12-20T09:05:00.000Z'
);
INSERT INTO servers (id, organization_id, connection_id, name, region, size, status, cloud_id, problem, attempts, next_attempt_at, created_at, updated_at) VALUES
	('srv_00000000000000000000000020', 'org_00000000000000000000000001', 'conn_00000000000000000000000001', 'web-2', 'fsn1', 'cx22', 'failed', '', '{"code":"invalid","text":"Refused."}', 2, '2026-12-20T09:00:40.000Z', '2026-12-20T09:00:00.000Z', '2026-12-20T09:01:00.000Z');
INSERT INTO servers (id, organization_id, name, region, size, status, cloud_id, join_nonce, join_expires_at, created_at, updated_at) VALUES
	('srv_00000000000000000000000030', 'org_00000000000000000000000001', 'web-3', '', '', 'running', '', x'6e', '2026-12-20T10:00:00.000Z', '2026-12-20T09:00:00.000Z', '2026-12-20T09:00:00.000Z'),
	('srv_00000000000000000000000015', 'org_00000000000000000000000002', 'web-1', '', '', 'running', '', NULL, NULL, '2026-12-20T11:00:00.000Z', '2026-12-20T11:00:00.000Z'),
	('srv_00000000000000000000000025', 'org_00000000000000000000000002', 'web-2', '', '', 'running', '', NULL, NULL, '2026-12-20T11:00:00.000Z', '2026-12-20T11:00:00.000Z');
WITH RECURSIVE n (i) AS (SELECT 4 UNION ALL SELECT i + 1 FROM n WHERE i < 257)
INSERT INTO servers (id, organization_id, name, region, size, status, cloud_id, created_at, updated_at)
SELECT printf('srv_%026d', i * 10), 'org_00000000000000000000000001', 'web-' || i, '', '', 'running', '', '2026-12-20T09:00:00.000Z', '2026-12-20T09:00:00.000Z' FROM n;

INSERT INTO jobs (id, organization_id, server_id, argv, state, exit_code, agent_key, started, output_len, output_omitted, created_at, ended_at) VALUES
	('job_00000000000000000000000001', 'org_00000000000000000000000001', 'srv_00000000000000000000000010', '["docker","pull","nginx"]', 'failed', 2, 'ssh-ed25519 A', 1, 8, 1024, '2026-12-20T09:10:00.000Z', '2026-12-20T09:11:00.000Z'),
	('job_00000000000000000000000002', 'org_00000000000000000000000001', 'srv_00000000000000000000000010', '["true"]', 'running', NULL, '', 0, 0, 0, '2026-12-20T09:12:00.000Z', NULL);

INSERT INTO job_output (job_id, start, data) VALUES
	('job_00000000000000000000000001', 0, x'6f6e650a'),
	('job_00000000000000000000000001', 4, x'74776f0a');

INSERT INTO server_metric_minutes VALUES
	('srv_00000000000000000000000010', 1797757200, 30, 4, 0.25, 0.5, 5, 6, 8, 98, 160, 1, 2, 3, 4);

INSERT INTO server_metric_hours VALUES
	('srv_00000000000000000000000010', 1797152400, 1800, 4, 0.125, 1, 5, 6, 8, 98, 160, 1, 2, 3, 4);
