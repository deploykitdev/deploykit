ALTER TABLE servers ADD COLUMN security_updates INTEGER NOT NULL DEFAULT 1 CHECK (security_updates IN (0, 1));
ALTER TABLE servers ADD COLUMN baseline TEXT CHECK (json_valid(baseline));
