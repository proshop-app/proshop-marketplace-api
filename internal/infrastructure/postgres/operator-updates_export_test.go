//go:build integration

package postgres

const (
	ExplainOperatorUpdates     = "EXPLAIN (ANALYZE, BUFFERS) " + selectOperatorUpdates
	ExplainParticipantArrivals = "EXPLAIN (ANALYZE, BUFFERS) " + countParticipantArrivals
	ExplainModerationArrivals  = "EXPLAIN (ANALYZE, BUFFERS) " + countModerationArrivals
)
