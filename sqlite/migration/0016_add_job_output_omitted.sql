ALTER TABLE jobs ADD COLUMN output_omitted INTEGER NOT NULL DEFAULT 0 CHECK (output_omitted >= 0);
