-- +goose NO TRANSACTION
-- +goose Up
-- Стабильный DEFAULT добавляется к старым строкам без перезаписи таблицы.
ALTER TABLE moderation_cases ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT statement_timestamp();
ALTER TABLE marketplace_tenant_deletions ADD COLUMN IF NOT EXISTS updated_at timestamptz;

CREATE INDEX CONCURRENTLY IF NOT EXISTS moderation_cases_updated_idx ON moderation_cases (updated_at);
CREATE INDEX CONCURRENTLY IF NOT EXISTS moderation_cases_opened_idx ON moderation_cases (opened_at);
CREATE INDEX CONCURRENTLY IF NOT EXISTS marketplace_tenant_deletions_updated_idx
    ON marketplace_tenant_deletions (updated_at) WHERE updated_at IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS marketplace_tenant_deletions_updated_idx;
DROP INDEX CONCURRENTLY IF EXISTS moderation_cases_opened_idx;
DROP INDEX CONCURRENTLY IF EXISTS moderation_cases_updated_idx;
ALTER TABLE marketplace_tenant_deletions DROP COLUMN IF EXISTS updated_at;
ALTER TABLE moderation_cases DROP COLUMN IF EXISTS updated_at;
