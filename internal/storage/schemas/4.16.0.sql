-- Keep the existing legacy tag namespace, and give each project environment
-- its own exact names. SQLite shared mode applies these changes atomically.
DROP INDEX {{ tenant "idx_tag_name" }};
CREATE UNIQUE INDEX {{ tenant "idx_tag_legacy_name" }} ON {{ tenant "tags" }} (Name COLLATE NOCASE) WHERE EnvironmentID = '';
CREATE UNIQUE INDEX {{ tenant "idx_tag_environment_name" }} ON {{ tenant "tags" }} (EnvironmentID, Name COLLATE BINARY) WHERE EnvironmentID <> '';

-- Preserve old links even if the same legacy tag was attached to multiple
-- environments. Unreadable orphan links are retained for normal integrity checks.
INSERT OR IGNORE INTO {{ tenant "tags" }} (Name, EnvironmentID)
SELECT DISTINCT t.Name, o.EnvironmentID
FROM {{ tenant "message_tags" }} AS m
JOIN {{ tenant "tags" }} AS t ON t.ID = m.TagID
JOIN {{ tenant "message_ownership" }} AS o ON o.Kind = 'email' AND o.RecordID = m.ID
WHERE t.Name IS NOT NULL AND o.EnvironmentID <> '' AND o.EnvironmentID <> '__messagepit_legacy_environment__';

UPDATE {{ tenant "message_tags" }}
SET TagID = (
    SELECT scoped.ID
    FROM {{ tenant "tags" }} AS original
    JOIN {{ tenant "message_ownership" }} AS o ON o.Kind = 'email' AND o.RecordID = {{ tenant "message_tags" }}.ID
    JOIN {{ tenant "tags" }} AS scoped ON scoped.EnvironmentID = o.EnvironmentID AND scoped.Name COLLATE BINARY = original.Name COLLATE BINARY
    WHERE original.ID = {{ tenant "message_tags" }}.TagID AND o.EnvironmentID <> '' AND o.EnvironmentID <> '__messagepit_legacy_environment__'
)
WHERE EXISTS (
    SELECT 1
    FROM {{ tenant "tags" }} AS original
    JOIN {{ tenant "message_ownership" }} AS o ON o.Kind = 'email' AND o.RecordID = {{ tenant "message_tags" }}.ID
    WHERE original.ID = {{ tenant "message_tags" }}.TagID AND original.Name IS NOT NULL AND o.EnvironmentID <> '' AND o.EnvironmentID <> '__messagepit_legacy_environment__'
);
