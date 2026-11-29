-- +goose Up
-- При пустой очереди статистика оценивает полный проход по индексу магазина в одну строку.
-- Старый MVCC-снимок при этом может удерживать тысячи мёртвых записей.
-- Bitmap-план начинает чтение с точного source_xid текущей транзакции.
ALTER FUNCTION publish_store_summary_changes() SET enable_indexscan TO off;
ALTER FUNCTION publish_store_summary_changes() SET enable_indexonlyscan TO off;

-- Очистка магазина читает зафиксированные порции по тому же курсору batch_no,id.
-- Второй индекс с ведущим tenant_id заставлял планировщик читать всю историю магазина.
DROP INDEX store_summary_changes_purge_idx;

-- +goose Down
CREATE INDEX store_summary_changes_purge_idx ON store_summary_changes (tenant_id,id);
ALTER FUNCTION publish_store_summary_changes() RESET enable_indexscan;
ALTER FUNCTION publish_store_summary_changes() RESET enable_indexonlyscan;
