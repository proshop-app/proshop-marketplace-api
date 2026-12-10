-- +goose NO TRANSACTION
-- +goose Up
ALTER TABLE marketplace_returns ADD COLUMN IF NOT EXISTS dispute_changed_at timestamptz;

-- Снимки без перехода в очередь или из неё не попадают в индекс.
CREATE INDEX CONCURRENTLY IF NOT EXISTS marketplace_returns_dispute_changed_idx
    ON marketplace_returns (dispute_changed_at) WHERE dispute_changed_at IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS marketplace_returns_dispute_changed_idx;
ALTER TABLE marketplace_returns DROP COLUMN IF EXISTS dispute_changed_at;
