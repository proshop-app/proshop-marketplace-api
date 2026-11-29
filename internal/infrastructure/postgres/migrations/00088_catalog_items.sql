-- +goose Up
CREATE TABLE catalog_items (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    match_key text UNIQUE,
    identity_root text NOT NULL,
    brand_key text NOT NULL,
    content jsonb NOT NULL,
    name_key text COLLATE "C" GENERATED ALWAYS AS
        (normalize(lower(trim(regexp_replace(content->>'name','[[:space:]]+', ' ', 'g'))), NFC)) STORED,
    state text NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'merged')),
    merged_into_id bigint REFERENCES catalog_items,
    version bigint NOT NULL DEFAULT 1,
    index_revision bigint NOT NULL DEFAULT 1,
    index_pending boolean NOT NULL DEFAULT true,
    changed_by text,
    merge_pending boolean NOT NULL DEFAULT false,
    moved integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((state = 'merged') = (merged_into_id IS NOT NULL)),
    CHECK (id <> merged_into_id)
);
CREATE INDEX catalog_items_merge_pending ON catalog_items(id) WHERE merge_pending;
CREATE INDEX catalog_items_pending ON catalog_items (id) WHERE index_pending;
CREATE INDEX catalog_items_names ON catalog_items (state, name_key, id);
CREATE INDEX catalog_items_redirects ON catalog_items (merged_into_id, id) WHERE merged_into_id IS NOT NULL;

CREATE TABLE catalog_item_barcodes (
    gtin text PRIMARY KEY,
    item_id bigint NOT NULL REFERENCES catalog_items
);
CREATE INDEX catalog_item_barcodes_item ON catalog_item_barcodes (item_id);

ALTER TABLE catalog_products ADD COLUMN item_id bigint REFERENCES catalog_items,
    ADD COLUMN item_link_source text CHECK (item_link_source IN ('created','exact_match','shop_selection','operator')),
    ADD COLUMN item_link_blocked boolean NOT NULL DEFAULT false,
    ADD CHECK ((item_id IS NULL) = (item_link_source IS NULL));
CREATE INDEX catalog_products_item ON catalog_products (item_id, tenant_id, product_id) WHERE item_id IS NOT NULL;
CREATE INDEX catalog_products_unassigned ON catalog_products (tenant_id, product_id)
    WHERE item_id IS NULL AND NOT item_link_blocked AND NOT deleted;

CREATE TABLE catalog_item_conflicts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    product_id text NOT NULL,
    requested_item_id bigint NOT NULL,
    product_revision bigint NOT NULL,
    evidence jsonb NOT NULL,
    reason text NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    resolved_at timestamptz,
    resolved_by text,
    resolution jsonb
);
CREATE UNIQUE INDEX catalog_item_conflicts_open ON catalog_item_conflicts (tenant_id, product_id)
    WHERE resolved_at IS NULL;
CREATE INDEX catalog_item_conflicts_tenant ON catalog_item_conflicts(tenant_id,id);
CREATE INDEX catalog_item_conflicts_status ON catalog_item_conflicts ((resolved_at IS NULL), id);

-- +goose StatementBegin
CREATE FUNCTION item_catalog_products_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE catalog_items SET index_pending=true, index_revision=index_revision+1
    WHERE id IN (SELECT link.id
        FROM old_rows o JOIN new_rows n USING (tenant_id, product_id)
        CROSS JOIN LATERAL (VALUES (o.item_id), (n.item_id)) link(id)
        WHERE (o.item_id, o.on_sale, o.price IS NULL)
           IS DISTINCT FROM (n.item_id, n.on_sale, n.price IS NULL));
    UPDATE catalog_item_conflicts c SET resolved_at=now(),updated_at=now(),version=c.version+1,
        resolution=jsonb_build_object('action','deleted','itemId',NULL)
    FROM new_rows n WHERE n.deleted AND (n.tenant_id,n.product_id)=(c.tenant_id,c.product_id)
        AND c.resolved_at IS NULL;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER item_catalog_products_update AFTER UPDATE ON catalog_products
REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION item_catalog_products_update();

-- +goose StatementBegin
CREATE FUNCTION item_catalog_products_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE catalog_items SET index_pending=true, index_revision=index_revision+1
    WHERE id IN (SELECT item_id FROM old_rows);
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER item_catalog_products_delete AFTER DELETE ON catalog_products
REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION item_catalog_products_delete();

-- +goose StatementBegin
CREATE FUNCTION item_moderation_verdicts_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE catalog_items SET index_pending=true, index_revision=index_revision+1
    WHERE id IN (SELECT p.item_id FROM old_rows o JOIN new_rows n USING (tenant_id,product_id)
        JOIN catalog_products p USING (tenant_id,product_id) WHERE (o.status='allowed') IS DISTINCT FROM (n.status='allowed'));
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER item_moderation_verdicts_update AFTER UPDATE ON moderation_verdicts
REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION item_moderation_verdicts_update();

-- +goose StatementBegin
CREATE FUNCTION item_moderation_verdicts_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE catalog_items SET index_pending=true, index_revision=index_revision+1
    WHERE id IN (SELECT p.item_id FROM new_rows n
        JOIN catalog_products p USING (tenant_id,product_id) WHERE n.status='allowed');
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER item_moderation_verdicts_insert AFTER INSERT ON moderation_verdicts
REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION item_moderation_verdicts_insert();

-- +goose StatementBegin
CREATE FUNCTION item_moderation_verdicts_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE catalog_items SET index_pending=true, index_revision=index_revision+1
    WHERE id IN (SELECT p.item_id FROM old_rows o
        JOIN catalog_products p USING (tenant_id,product_id) WHERE o.status='allowed');
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER item_moderation_verdicts_delete AFTER DELETE ON moderation_verdicts
REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION item_moderation_verdicts_delete();

-- +goose StatementBegin
CREATE FUNCTION item_shop_directory_changes_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE catalog_items SET index_pending=true, index_revision=index_revision+1
    WHERE id IN (SELECT p.item_id FROM old_rows o JOIN new_rows n USING (tenant_id)
        JOIN catalog_products p USING (tenant_id) WHERE (o.offer_enabled, o.offer_active) IS DISTINCT FROM (n.offer_enabled, n.offer_active));
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER item_shop_directory_changes_update AFTER UPDATE ON shop_directory_changes
REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION item_shop_directory_changes_update();

-- +goose StatementBegin
CREATE FUNCTION item_participants_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE catalog_items SET index_pending=true, index_revision=index_revision+1
    WHERE id IN (SELECT p.item_id FROM old_rows o JOIN new_rows n USING (tenant_id)
        JOIN catalog_products p USING (tenant_id) WHERE (o.enabled, o.delivery_valid) IS DISTINCT FROM (n.enabled, n.delivery_valid));
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER item_participants_update AFTER UPDATE ON participants
REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION item_participants_update();

-- +goose StatementBegin
CREATE FUNCTION item_tenants_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE catalog_items SET index_pending=true, index_revision=index_revision+1
    WHERE id IN (SELECT p.item_id FROM old_rows o JOIN new_rows n USING (tenant_id)
        JOIN catalog_products p USING (tenant_id) WHERE (o.status) IS DISTINCT FROM (n.status));
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER item_tenants_update AFTER UPDATE ON tenants
REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION item_tenants_update();

-- +goose StatementBegin
CREATE FUNCTION item_membership_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE catalog_items SET index_pending=true, index_revision=index_revision+1
    WHERE id IN (SELECT p.item_id FROM new_rows JOIN catalog_products p USING (tenant_id));
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER participants_item_membership_insert AFTER INSERT ON participants
REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION item_membership_insert();
CREATE TRIGGER tenants_item_membership_insert AFTER INSERT ON tenants
REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION item_membership_insert();
CREATE TRIGGER shop_directory_changes_item_membership_insert AFTER INSERT ON shop_directory_changes
REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION item_membership_insert();
CREATE TRIGGER marketplace_tenant_deletions_item_membership_insert AFTER INSERT ON marketplace_tenant_deletions
REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION item_membership_insert();
-- +goose StatementBegin
CREATE FUNCTION item_membership_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE catalog_items SET index_pending=true, index_revision=index_revision+1
    WHERE id IN (SELECT p.item_id FROM old_rows JOIN catalog_products p USING (tenant_id));
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER participants_item_membership_delete AFTER DELETE ON participants
REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION item_membership_delete();
CREATE TRIGGER tenants_item_membership_delete AFTER DELETE ON tenants
REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION item_membership_delete();
CREATE TRIGGER shop_directory_changes_item_membership_delete AFTER DELETE ON shop_directory_changes
REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION item_membership_delete();
CREATE TRIGGER marketplace_tenant_deletions_item_membership_delete AFTER DELETE ON marketplace_tenant_deletions
REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION item_membership_delete();

-- +goose Down
DROP TRIGGER participants_item_membership_insert ON participants;
DROP TRIGGER tenants_item_membership_insert ON tenants;
DROP TRIGGER shop_directory_changes_item_membership_insert ON shop_directory_changes;
DROP TRIGGER marketplace_tenant_deletions_item_membership_insert ON marketplace_tenant_deletions;
DROP FUNCTION item_membership_insert();
DROP TRIGGER participants_item_membership_delete ON participants;
DROP TRIGGER tenants_item_membership_delete ON tenants;
DROP TRIGGER shop_directory_changes_item_membership_delete ON shop_directory_changes;
DROP TRIGGER marketplace_tenant_deletions_item_membership_delete ON marketplace_tenant_deletions;
DROP FUNCTION item_membership_delete();

DROP TRIGGER item_catalog_products_update ON catalog_products;
DROP FUNCTION item_catalog_products_update();
DROP TRIGGER item_catalog_products_delete ON catalog_products;
DROP FUNCTION item_catalog_products_delete();
DROP TRIGGER item_moderation_verdicts_update ON moderation_verdicts;
DROP FUNCTION item_moderation_verdicts_update();
DROP TRIGGER item_moderation_verdicts_insert ON moderation_verdicts;
DROP FUNCTION item_moderation_verdicts_insert();
DROP TRIGGER item_moderation_verdicts_delete ON moderation_verdicts;
DROP FUNCTION item_moderation_verdicts_delete();
DROP TRIGGER item_shop_directory_changes_update ON shop_directory_changes;
DROP FUNCTION item_shop_directory_changes_update();
DROP TRIGGER item_participants_update ON participants;
DROP FUNCTION item_participants_update();
DROP TRIGGER item_tenants_update ON tenants;
DROP FUNCTION item_tenants_update();
DROP TABLE catalog_item_conflicts;
ALTER TABLE catalog_products DROP COLUMN item_id, DROP COLUMN item_link_source, DROP COLUMN item_link_blocked;
DROP TABLE catalog_item_barcodes, catalog_items;
