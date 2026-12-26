CREATE INDEX entries_creation_seconds
ON entries (CAST(STRFTIME('%s', creation_time) AS INTEGER));
