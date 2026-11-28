-- Matched HTTP mocks can delay their local responses by up to ten seconds.
ALTER TABLE {{ tenant "http_mock_rules" }}
	ADD COLUMN DelayMS INTEGER NOT NULL DEFAULT 0 CHECK (typeof(DelayMS) = 'integer' AND DelayMS BETWEEN 0 AND 10000);
