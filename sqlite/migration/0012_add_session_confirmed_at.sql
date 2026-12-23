ALTER TABLE sessions ADD COLUMN confirmed_at TEXT CHECK (confirmed_at IS strftime('%Y-%m-%dT%H:%M:%fZ', confirmed_at));
