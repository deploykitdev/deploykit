CREATE TABLE server_metric_minutes (
	server_id        TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE CHECK (server_id GLOB 'srv_*' AND length(server_id) = 30),
	start            INTEGER NOT NULL CHECK (start >= 0 AND start % 60 = 0),
	samples          INTEGER NOT NULL CHECK (samples > 0),
	cores            INTEGER NOT NULL CHECK (cores >= 0),
	cpu              REAL NOT NULL CHECK (cpu BETWEEN 0 AND 1),
	cpu_peak         REAL NOT NULL CHECK (cpu_peak BETWEEN 0 AND 1),
	memory_used      INTEGER NOT NULL CHECK (memory_used >= 0),
	memory_peak      INTEGER NOT NULL CHECK (memory_peak >= 0),
	memory_total     INTEGER NOT NULL CHECK (memory_total >= 0),
	disk_used        INTEGER NOT NULL CHECK (disk_used >= 0),
	disk_total       INTEGER NOT NULL CHECK (disk_total >= 0),
	network_in       INTEGER NOT NULL CHECK (network_in >= 0),
	network_in_peak  INTEGER NOT NULL CHECK (network_in_peak >= 0),
	network_out      INTEGER NOT NULL CHECK (network_out >= 0),
	network_out_peak INTEGER NOT NULL CHECK (network_out_peak >= 0),
	PRIMARY KEY (server_id, start)
) STRICT, WITHOUT ROWID;

CREATE TABLE server_metric_hours (
	server_id        TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE CHECK (server_id GLOB 'srv_*' AND length(server_id) = 30),
	start            INTEGER NOT NULL CHECK (start >= 0 AND start % 3600 = 0),
	samples          INTEGER NOT NULL CHECK (samples > 0),
	cores            INTEGER NOT NULL CHECK (cores >= 0),
	cpu              REAL NOT NULL CHECK (cpu BETWEEN 0 AND 1),
	cpu_peak         REAL NOT NULL CHECK (cpu_peak BETWEEN 0 AND 1),
	memory_used      INTEGER NOT NULL CHECK (memory_used >= 0),
	memory_peak      INTEGER NOT NULL CHECK (memory_peak >= 0),
	memory_total     INTEGER NOT NULL CHECK (memory_total >= 0),
	disk_used        INTEGER NOT NULL CHECK (disk_used >= 0),
	disk_total       INTEGER NOT NULL CHECK (disk_total >= 0),
	network_in       INTEGER NOT NULL CHECK (network_in >= 0),
	network_in_peak  INTEGER NOT NULL CHECK (network_in_peak >= 0),
	network_out      INTEGER NOT NULL CHECK (network_out >= 0),
	network_out_peak INTEGER NOT NULL CHECK (network_out_peak >= 0),
	PRIMARY KEY (server_id, start)
) STRICT, WITHOUT ROWID;
