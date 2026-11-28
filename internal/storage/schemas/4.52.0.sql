-- Prior HTTP mock response configurations are retained per rule for inspection and restore.
CREATE TABLE {{ tenant "http_mock_rule_history" }} (
	ID INTEGER PRIMARY KEY,
	RuleID TEXT NOT NULL,
	EnvironmentID TEXT NOT NULL,
	Method TEXT NOT NULL,
	Path TEXT NOT NULL,
	Status INTEGER NOT NULL CHECK (Status BETWEEN 200 AND 599),
	ContentType TEXT NOT NULL,
	Body TEXT NOT NULL CHECK (length(CAST(Body AS BLOB)) <= 4096),
	Headers TEXT NOT NULL DEFAULT '[]',
	DelayMS INTEGER NOT NULL DEFAULT 0 CHECK (DelayMS BETWEEN 0 AND 10000),
	Matchers TEXT NOT NULL DEFAULT '{"query":[],"header":[]}',
	Scenarios TEXT NOT NULL DEFAULT '[]',
	Created INTEGER NOT NULL
);
CREATE INDEX {{ tenant "idx_http_mock_rule_history_rule" }} ON {{ tenant "http_mock_rule_history" }} (EnvironmentID, RuleID, ID DESC);
CREATE TRIGGER {{ tenant "delete_http_mock_rule_history" }}
AFTER DELETE ON {{ tenant "http_mock_rules" }} BEGIN
	DELETE FROM {{ tenant "http_mock_rule_history" }} WHERE RuleID = OLD.ID AND EnvironmentID = OLD.EnvironmentID;
END;
