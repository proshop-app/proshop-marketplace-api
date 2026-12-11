-- +goose Up
-- Старые экземпляры приложения ещё вызывают marketplace_offer_url_lock_key(text)
-- при записи пачки до завершения обновления приложения.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION assign_marketplace_offer_url() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    base text;
    candidate text;
    sku text;
    suffix text;
    attempt integer := 0;
BEGIN
    IF NEW.deleted THEN
        RETURN NEW;
    END IF;
    IF TG_OP = 'UPDATE' AND NOT OLD.deleted AND (NEW.card->>'url') = (OLD.card->>'url') THEN
        RETURN NEW;
    END IF;
    base := marketplace_offer_url_base(NEW.card, NEW.product_id);
    IF TG_OP = 'UPDATE' AND NOT OLD.deleted AND base = OLD.card->>'url' THEN
        NEW.card := jsonb_set(NEW.card, '{url}', to_jsonb(base));
        RETURN NEW;
    END IF;
    candidate := base;
    LOOP
        EXIT WHEN NOT EXISTS (
            SELECT FROM catalog_products p
            WHERE p.tenant_id = NEW.tenant_id AND NOT p.deleted
              AND lower(p.card->>'url') = candidate AND p.product_id <> NEW.product_id
        );
        attempt := attempt + 1;
        IF attempt = 1 THEN
            sku := left(marketplace_product_slug(NEW.card->>'sku'), 198);
            IF COALESCE(sku, '') <> '' THEN
                candidate := left(base, 199 - length(sku)) || '-' || sku;
                CONTINUE;
            END IF;
            attempt := 2;
        END IF;
        suffix := '-' || md5(NEW.product_id);
        IF attempt > 2 THEN
            suffix := suffix || '-' || (attempt - 2);
        END IF;
        candidate := left(base, 200 - length(suffix)) || suffix;
    END LOOP;
    -- Уникальный индекс ждёт незавершённую запись того же адреса. Берём ключ
    -- выбранного адреса без ожидания, чтобы встречные пачки могли сразу откатиться.
    -- Если конкурент уже успел зафиксироваться после чтения, индекс вернёт 23505.
    IF NOT pg_try_advisory_xact_lock(hashtextextended(candidate, hashtextextended(NEW.tenant_id, 99))) THEN
        RAISE EXCEPTION 'адрес товара назначается параллельно'
            USING ERRCODE = '40001', CONSTRAINT = 'catalog_products_offer_url_idx';
    END IF;
    NEW.card := jsonb_set(NEW.card, '{url}', to_jsonb(candidate));
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION assign_marketplace_offer_url() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    base text;
    candidate text;
    sku text;
    suffix text;
    attempt integer := 0;
BEGIN
    IF NEW.deleted THEN
        RETURN NEW;
    END IF;
    IF TG_OP = 'UPDATE' AND (NEW.card->>'url') = (OLD.card->>'url') THEN
        RETURN NEW;
    END IF;
    base := marketplace_offer_url_base(NEW.card, NEW.product_id);
    IF TG_OP = 'UPDATE' AND base = OLD.card->>'url' THEN
        NEW.card := jsonb_set(NEW.card, '{url}', to_jsonb(base));
        RETURN NEW;
    END IF;
    -- Все кандидаты магазина делят один ключ до COMMIT. Проверка после
    -- блокировки видит адреса, записанные завершившимся конкурентом.
    PERFORM pg_advisory_xact_lock(marketplace_offer_url_lock_key(NEW.tenant_id));
    candidate := base;
    LOOP
        EXIT WHEN NOT EXISTS (
            SELECT FROM catalog_products p
            WHERE p.tenant_id = NEW.tenant_id AND NOT p.deleted
              AND lower(p.card->>'url') = candidate AND p.product_id <> NEW.product_id
        );
        attempt := attempt + 1;
        IF attempt = 1 THEN
            sku := left(marketplace_product_slug(NEW.card->>'sku'), 198);
            IF COALESCE(sku, '') <> '' THEN
                candidate := left(base, 199 - length(sku)) || '-' || sku;
                CONTINUE;
            END IF;
            attempt := 2;
        END IF;
        suffix := '-' || md5(NEW.product_id);
        IF attempt > 2 THEN
            suffix := suffix || '-' || (attempt - 2);
        END IF;
        candidate := left(base, 200 - length(suffix)) || suffix;
    END LOOP;
    NEW.card := jsonb_set(NEW.card, '{url}', to_jsonb(candidate));
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
