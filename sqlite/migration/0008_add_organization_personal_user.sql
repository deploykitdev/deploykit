CREATE TABLE organizations_new (
	id               TEXT PRIMARY KEY CHECK (id GLOB 'org_*' AND length(id) = 30),
	name             TEXT NOT NULL,
	type             TEXT NOT NULL CHECK (type IN ('personal', 'shared')),
	personal_user_id TEXT UNIQUE REFERENCES users (id) ON DELETE CASCADE CHECK (personal_user_id GLOB 'user_*' AND length(personal_user_id) = 31),
	created_at       TEXT NOT NULL CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%fZ', created_at)),
	updated_at       TEXT NOT NULL CHECK (updated_at IS strftime('%Y-%m-%dT%H:%M:%fZ', updated_at)),
	CHECK ((type = 'personal') = (personal_user_id IS NOT NULL))
) STRICT;

INSERT INTO organizations_new (id, name, type, personal_user_id, created_at, updated_at)
SELECT o.id, o.name, o.type,
       CASE o.type WHEN 'personal' THEN (
           SELECT m.user_id FROM members m
           WHERE m.organization_id = o.id AND m.role = 'owner'
           ORDER BY m.id LIMIT 1
       ) END,
       o.created_at, o.updated_at
FROM organizations o;

DROP TABLE organizations;
ALTER TABLE organizations_new RENAME TO organizations;
