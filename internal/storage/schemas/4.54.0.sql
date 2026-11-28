-- Linked OIDC identities for local users (multi-provider; keyed by iss+sub).
-- HasPassword=0 marks JIT SSO shell accounts that cannot password-login until a password is set.
ALTER TABLE {{ tenant "local_users" }} ADD COLUMN HasPassword INTEGER NOT NULL DEFAULT 1;
CREATE TABLE IF NOT EXISTS {{ tenant "user_identities" }} (
	Issuer TEXT NOT NULL,
	Subject TEXT NOT NULL,
	ProviderID TEXT NOT NULL,
	UserID TEXT NOT NULL,
	Email TEXT NOT NULL DEFAULT '',
	LinkedAt INTEGER NOT NULL,
	PRIMARY KEY (Issuer, Subject),
	UNIQUE (UserID, ProviderID)
);
CREATE INDEX IF NOT EXISTS {{ tenant "idx_user_identities_user" }}
	ON {{ tenant "user_identities" }} (UserID);
CREATE INDEX IF NOT EXISTS {{ tenant "idx_user_identities_provider" }}
	ON {{ tenant "user_identities" }} (ProviderID, Subject);
