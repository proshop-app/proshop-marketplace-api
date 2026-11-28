-- +goose Up
ALTER TABLE offer_index_rebuild ALTER COLUMN started_at SET DEFAULT now(),
    ADD COLUMN capture_epoch smallint NOT NULL DEFAULT 0;

CREATE TABLE offer_index_journal (
    generation text NOT NULL,
    tenant_id text NOT NULL,
    product_id text NOT NULL,
    epoch smallint NOT NULL,
    PRIMARY KEY (generation, tenant_id, product_id)
);
CREATE INDEX offer_index_journal_epoch ON offer_index_journal (generation, epoch, tenant_id, product_id);

-- +goose StatementBegin
CREATE FUNCTION record_offer_index_task() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    current_generation text;
    current_epoch smallint;
    product_key text := '';
BEGIN
    IF NEW.kind = 'catalog.offer.sync' THEN
        product_key := COALESCE(NULLIF(NEW.payload->>'productId', ''), '~tile~' || NULLIF(NEW.payload->>'tileKey', ''));
        IF product_key IS NULL THEN
            RETURN NEW;
        END IF;
    END IF;

    -- После ожидания берём свежий снимок: эпоха могла закрыться или смениться.
    PERFORM pg_advisory_xact_lock_shared(48271, 83);
    SELECT generation, capture_epoch INTO current_generation, current_epoch
    FROM offer_index_rebuild WHERE singleton;
    IF current_epoch <> 0 THEN
        INSERT INTO offer_index_journal (generation, tenant_id, product_id, epoch)
        VALUES (current_generation, NEW.tenant_id, product_key, current_epoch)
        ON CONFLICT (generation, tenant_id, product_id) DO UPDATE SET epoch = EXCLUDED.epoch
        WHERE offer_index_journal.epoch < EXCLUDED.epoch;
    END IF;
    RETURN NEW;
END;
$$;

-- BEFORE захватывает ключ даже при склейке задачи через ON CONFLICT.
CREATE TRIGGER record_offer_index_task BEFORE INSERT ON outbox
FOR EACH ROW WHEN (NEW.kind IN ('catalog.offer.sync', 'catalog.tenant.sync',
    'catalog.shop.visibility', 'catalog.shop.visibility.sweep'))
EXECUTE FUNCTION record_offer_index_task();
-- +goose StatementEnd

ALTER TABLE outbox DISABLE TRIGGER record_offer_index_task;

-- +goose StatementBegin
-- Состояние триггера меняет владелец outbox. Роли приложения пишут только данные.
CREATE FUNCTION set_offer_index_journal_capture() RETURNS trigger LANGUAGE plpgsql
SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF NEW.capture_epoch = 0 AND OLD.capture_epoch <> 0 THEN
        ALTER TABLE public.outbox DISABLE TRIGGER record_offer_index_task;
    ELSIF NEW.capture_epoch <> 0 AND
        (TG_OP = 'INSERT' OR NEW.generation <> OLD.generation OR OLD.capture_epoch = 0) THEN
        TRUNCATE public.offer_index_journal;
        ALTER TABLE public.outbox ENABLE TRIGGER record_offer_index_task;
    END IF;
    RETURN NULL;
END;
$$;
REVOKE ALL ON FUNCTION set_offer_index_journal_capture() FROM PUBLIC;

CREATE TRIGGER set_offer_index_journal_capture AFTER INSERT OR UPDATE OF capture_epoch ON offer_index_rebuild
FOR EACH ROW EXECUTE FUNCTION set_offer_index_journal_capture();
-- +goose StatementEnd

ALTER TABLE shop_directory_changes
    ADD COLUMN offer_enabled boolean NOT NULL DEFAULT true,
    ADD COLUMN offer_active boolean NOT NULL DEFAULT true,
    ADD COLUMN offer_revision bigint NOT NULL DEFAULT 0;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION record_shop_directory_change(changed_tenant text, next_card jsonb)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    previous_card jsonb;
    hidden boolean;
    next_revision bigint;
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended(changed_tenant, 84));
    SELECT card, NOT (offer_enabled AND offer_active) INTO previous_card, hidden
    FROM shop_directory_changes WHERE tenant_id = changed_tenant;
    IF hidden THEN
        next_card := NULL;
    END IF;
    IF previous_card IS NOT DISTINCT FROM next_card THEN
        RETURN;
    END IF;

    UPDATE shop_directory_revision SET revision = revision + 1 RETURNING revision INTO next_revision;
    INSERT INTO shop_directory_changes (tenant_id, revision, card)
    VALUES (changed_tenant, next_revision, next_card)
    ON CONFLICT (tenant_id) DO UPDATE SET revision = EXCLUDED.revision, card = EXCLUDED.card;
END;
$$;

CREATE FUNCTION record_shop_offer_visibility(changed_tenant text, participant_change boolean, available boolean)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
    prior_enabled boolean;
    prior_active boolean;
    enabled boolean;
    active boolean;
    hidden boolean;
    next_revision bigint;
BEGIN
    -- Карточка и видимость используют одну запись и порядок блокировок.
    -- Каждая сторона меняет свой признак, даже если другой сейчас скрывает магазин.
    PERFORM pg_advisory_xact_lock(hashtextextended(changed_tenant, 84));
    SELECT offer_enabled, offer_active INTO prior_enabled, prior_active
    FROM shop_directory_changes WHERE tenant_id = changed_tenant;
    enabled := COALESCE(prior_enabled, true);
    active := COALESCE(prior_active, true);
    hidden := NOT (enabled AND active);
    IF participant_change THEN
        enabled := available;
    ELSE
        active := available;
    END IF;
    IF enabled = COALESCE(prior_enabled, true) AND active = COALESCE(prior_active, true) THEN
        RETURN false;
    END IF;
    IF hidden = NOT (enabled AND active) THEN
        UPDATE shop_directory_changes SET offer_enabled = enabled, offer_active = active
        WHERE tenant_id = changed_tenant;
        RETURN false;
    END IF;

    UPDATE shop_directory_revision SET revision = revision + 1 RETURNING revision INTO next_revision;
    INSERT INTO shop_directory_changes (tenant_id, revision, offer_enabled, offer_active, offer_revision)
    VALUES (changed_tenant, next_revision, enabled, active, next_revision)
    ON CONFLICT (tenant_id) DO UPDATE SET
        revision = EXCLUDED.revision,
        card = NULL,
        offer_enabled = EXCLUDED.offer_enabled,
        offer_active = EXCLUDED.offer_active,
        offer_revision = EXCLUDED.offer_revision;
    RETURN true;
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION record_shop_offer_visibility(text, boolean, boolean);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION record_shop_directory_change(changed_tenant text, next_card jsonb)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    previous_card jsonb;
    next_revision bigint;
BEGIN
    SELECT card INTO previous_card FROM shop_directory_changes WHERE tenant_id = changed_tenant;
    IF previous_card IS NOT DISTINCT FROM next_card THEN
        RETURN;
    END IF;

    UPDATE shop_directory_revision SET revision = revision + 1 RETURNING revision INTO next_revision;
    INSERT INTO shop_directory_changes (tenant_id, revision, card)
    VALUES (changed_tenant, next_revision, next_card)
    ON CONFLICT (tenant_id) DO UPDATE SET revision = EXCLUDED.revision, card = EXCLUDED.card;
END;
$$;
-- +goose StatementEnd
ALTER TABLE shop_directory_changes DROP COLUMN offer_enabled, DROP COLUMN offer_active, DROP COLUMN offer_revision;
DROP TRIGGER set_offer_index_journal_capture ON offer_index_rebuild;
DROP FUNCTION set_offer_index_journal_capture();
DROP TRIGGER record_offer_index_task ON outbox;
DROP FUNCTION record_offer_index_task();
DROP TABLE offer_index_journal;
ALTER TABLE offer_index_rebuild DROP COLUMN capture_epoch,
    ALTER COLUMN started_at DROP DEFAULT;
