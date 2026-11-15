-- A null value on an already archived stream means the archive time predates
-- this field and is unknown; existing timestamps must not be invented.
ALTER TABLE {{ tenant "email_streams" }} ADD COLUMN ArchivedAt INTEGER;
