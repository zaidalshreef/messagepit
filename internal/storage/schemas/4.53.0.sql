-- Exclusive standalone POP3 maildrop lease and pinned snapshot IDs.
-- Applied on SQLite and standalone rqlite. Expiry uses application-supplied
-- millisecond timestamps (never local trigger time). Guards HTTP/search/bulk
-- deletes of pinned messages while a TRANSACTION holds the lease.
-- On rqlite, prune skips pinned IDs inside the atomic batch.
CREATE TABLE {{ tenant "standalone_maildrop_lease" }} (
	MaildropKey TEXT PRIMARY KEY NOT NULL,
	Token TEXT NOT NULL UNIQUE,
	AcquiredAt INTEGER NOT NULL,
	ExpiresAt INTEGER NOT NULL
);
CREATE TABLE {{ tenant "standalone_maildrop_lease_pins" }} (
	MaildropKey TEXT NOT NULL,
	MessageID TEXT NOT NULL,
	PRIMARY KEY (MaildropKey, MessageID)
);
CREATE INDEX {{ tenant "idx_standalone_maildrop_lease_pins_message" }}
	ON {{ tenant "standalone_maildrop_lease_pins" }} (MessageID);
CREATE INDEX {{ tenant "idx_standalone_maildrop_lease_expires" }}
	ON {{ tenant "standalone_maildrop_lease" }} (ExpiresAt);
