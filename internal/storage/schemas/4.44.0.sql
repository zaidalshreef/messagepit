-- Earlier captures do not contain request authority or the escaped path.
ALTER TABLE {{ tenant "webhook_requests" }} ADD COLUMN Authority TEXT NOT NULL DEFAULT '';
ALTER TABLE {{ tenant "webhook_requests" }} ADD COLUMN EscapedPath TEXT NOT NULL DEFAULT '';
