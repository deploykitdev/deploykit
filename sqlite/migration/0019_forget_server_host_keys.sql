UPDATE servers SET ssh_host_key = '';
ALTER TABLE servers DROP COLUMN ssh_host_key_verified;
ALTER TABLE servers DROP COLUMN ssh_host_key_id;
