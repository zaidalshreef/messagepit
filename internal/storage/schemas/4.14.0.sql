-- Existing mock rules have no custom response headers.
ALTER TABLE {{ tenant "http_mock_rules" }} ADD COLUMN Headers TEXT NOT NULL DEFAULT '[]';
