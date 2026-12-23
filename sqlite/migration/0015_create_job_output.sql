CREATE TABLE job_output (
	job_id TEXT NOT NULL REFERENCES jobs (id) ON DELETE CASCADE CHECK (job_id GLOB 'job_*' AND length(job_id) = 30),
	start  INTEGER NOT NULL CHECK (start >= 0),
	data   BLOB NOT NULL CHECK (length(data) > 0),
	PRIMARY KEY (job_id, start)
) STRICT;
