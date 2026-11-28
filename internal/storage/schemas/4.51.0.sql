-- HTTP mock rules may require optional query and header equals matchers.
ALTER TABLE {{ tenant "http_mock_rules" }}
	ADD COLUMN Matchers TEXT NOT NULL DEFAULT '{"query":[],"header":[]}';
