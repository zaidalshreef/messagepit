-- Matched HTTP mocks can walk a bounded sequence of response steps per rule.
ALTER TABLE {{ tenant "http_mock_rules" }}
	ADD COLUMN Scenarios TEXT NOT NULL DEFAULT '[]';
ALTER TABLE {{ tenant "http_mock_rules" }}
	ADD COLUMN CallCount INTEGER NOT NULL DEFAULT 0 CHECK (typeof(CallCount) = 'integer' AND CallCount BETWEEN 0 AND 1000000000);
