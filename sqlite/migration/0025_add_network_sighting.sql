ALTER TABLE servers ADD COLUMN network_sighting TEXT;

DROP INDEX servers_network_key;
CREATE UNIQUE INDEX servers_network_key ON servers (network ->> 'key');
