-- +goose Up
ALTER TABLE participants ADD COLUMN allow_content_copy boolean NOT NULL DEFAULT false;

CREATE INDEX catalog_products_shop_items ON catalog_products (tenant_id, item_id)
    WHERE item_id IS NOT NULL AND NOT deleted;

CREATE TABLE catalog_item_permission_refresh (
    tenant_id text PRIMARY KEY REFERENCES participants(tenant_id) ON DELETE CASCADE,
    after_item_id bigint NOT NULL DEFAULT 0,
    queued_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX catalog_item_permission_refresh_order ON catalog_item_permission_refresh (queued_at, tenant_id);

-- +goose StatementBegin
CREATE FUNCTION queue_item_permission_refresh() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO catalog_item_permission_refresh (tenant_id)
    VALUES (NEW.tenant_id)
    ON CONFLICT (tenant_id) DO UPDATE SET after_item_id=0, queued_at=now();
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER queue_item_permission_refresh AFTER UPDATE OF allow_content_copy ON participants
FOR EACH ROW WHEN (OLD.allow_content_copy IS DISTINCT FROM NEW.allow_content_copy)
EXECUTE FUNCTION queue_item_permission_refresh();

-- +goose StatementBegin
CREATE FUNCTION item_content_source_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE catalog_items SET index_pending=true, index_revision=index_revision+1
    WHERE id IN (
        SELECT n.item_id FROM old_rows o JOIN new_rows n USING (tenant_id, product_id)
        JOIN participants pa ON pa.tenant_id=n.tenant_id AND pa.allow_content_copy
        WHERE n.item_id IS NOT NULL AND NOT n.deleted AND o.item_id=n.item_id
          AND (o.on_sale, o.price IS NULL) IS NOT DISTINCT FROM (n.on_sale, n.price IS NULL)
          AND (o.item_link_source, o.card->'description', o.card->'image', o.card->'assets')
              IS DISTINCT FROM (n.item_link_source, n.card->'description', n.card->'image', n.card->'assets')
    );
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER item_content_source_update AFTER UPDATE ON catalog_products
REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION item_content_source_update();

-- +goose Down
DROP TRIGGER item_content_source_update ON catalog_products;
DROP FUNCTION item_content_source_update();
DROP TRIGGER queue_item_permission_refresh ON participants;
DROP FUNCTION queue_item_permission_refresh();
DROP TABLE catalog_item_permission_refresh;
DROP INDEX catalog_products_shop_items;
ALTER TABLE participants DROP COLUMN allow_content_copy;
