ALTER TABLE servers ADD COLUMN network_address TEXT CHECK (network_address GLOB '10.93.*');
ALTER TABLE servers ADD COLUMN network TEXT CHECK (json_valid(network));

UPDATE servers SET network_address = (
	SELECT printf('10.93.%d.%d', number / 256, number % 256)
	FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY organization_id ORDER BY id) AS number FROM servers) numbered
	WHERE numbered.id = servers.id
);

CREATE UNIQUE INDEX servers_network_address ON servers (organization_id, network_address);
CREATE UNIQUE INDEX servers_network_key ON servers (organization_id, network ->> 'key');
