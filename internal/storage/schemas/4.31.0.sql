-- Keep correlated IDs in page order without sorting large groups of tied timestamps.
CREATE INDEX IF NOT EXISTS {{ tenant "idx_correlation_ordered" }}
	ON {{ tenant "capture_correlations" }} (CorrelationID, Created DESC, Kind, RecordID);
DROP INDEX IF EXISTS {{ tenant "idx_correlation_lookup" }};
