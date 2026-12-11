-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION marketplace_product_slug(title text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT COALESCE(string_agg(
        CASE
            WHEN ch ~ '^[a-z0-9]$' THEN ch
            WHEN ch ~ U&'^[\0009-\000D\0020\00A0\1680\2000-\200A\2028\2029\202F\205F\3000\FEFF_-]$' THEN '-'
            ELSE (ARRAY['yo','a','b','v','g','d','e','zh','z','i','y','k','l','m','n','o','p',
                        'r','s','t','u','f','h','c','ch','sh','shch','','y','','e','yu','ya'])[
                strpos('ёабвгдежзийклмнопрстуфхцчшщъыьэюя', ch)]
        END, '' ORDER BY n), '')
    FROM regexp_split_to_table(
        translate(lower(title COLLATE "C"),
            'ЁАБВГДЕЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ', 'ёабвгдежзийклмнопрстуфхцчшщъыьэюя'), ''
    ) WITH ORDINALITY AS letters(ch, n)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION marketplace_offer_url_base(card jsonb, product text) RETURNS text
LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE
        WHEN lower(card->>'url' COLLATE "C") ~ '^[a-z0-9-]+$'
            THEN left(lower(card->>'url' COLLATE "C"), 200)
        ELSE COALESCE(NULLIF(left(marketplace_product_slug(card->>'name'), 200), ''), 'product-' || md5(product))
    END
$$;
-- +goose StatementEnd

-- При дубле первым оставляем корректный адрес магазина. Остальным назначаем
-- свободные номера в пределах числа дублей и занятых суффиксов магазина.
WITH candidates AS MATERIALIZED (
    SELECT tenant_id, product_id, marketplace_offer_url_base(card, product_id) AS base,
        COALESCE(lower(card->>'url' COLLATE "C") ~ '^[a-z0-9-]{1,200}$', false) AS supplied
    FROM catalog_products WHERE NOT deleted
), ranked AS (
    SELECT *, row_number() OVER (PARTITION BY tenant_id, base ORDER BY supplied DESC, product_id) AS position
    FROM candidates
), duplicates AS (
    SELECT tenant_id, product_id, base, row_number() OVER (PARTITION BY tenant_id ORDER BY product_id) AS slot
    FROM ranked WHERE position > 1
), needed AS (
    SELECT tenant_id, count(*) AS slots FROM duplicates GROUP BY tenant_id
), occupied AS MATERIALIZED (
    SELECT DISTINCT r.tenant_id, substring(r.base FROM '-mp-([1-9][0-9]{0,17})$')::bigint AS number
    FROM ranked r JOIN needed USING (tenant_id)
    WHERE r.position = 1 AND r.base ~ '-mp-[1-9][0-9]{0,17}$'
), occupied_counts AS (
    SELECT tenant_id, count(*) AS slots FROM occupied GROUP BY tenant_id
), available AS (
    SELECT n.tenant_id, g.number, row_number() OVER (PARTITION BY n.tenant_id ORDER BY g.number) AS slot
    FROM needed n
    LEFT JOIN occupied_counts c USING (tenant_id)
    CROSS JOIN LATERAL generate_series(1, n.slots + COALESCE(c.slots, 0)) AS g(number)
    LEFT JOIN occupied o ON o.tenant_id = n.tenant_id AND o.number = g.number
    WHERE o.number IS NULL
), addresses AS (
    SELECT tenant_id, product_id, base AS url FROM ranked WHERE position = 1
    UNION ALL
    SELECT d.tenant_id, d.product_id, left(d.base, 196 - length(a.number::text)) || '-mp-' || a.number
    FROM duplicates d JOIN available a USING (tenant_id, slot)
)
UPDATE catalog_products p
SET card = jsonb_set(p.card, '{url}', to_jsonb(a.url)),
    version = p.version + 1
FROM addresses a
WHERE p.tenant_id = a.tenant_id AND p.product_id = a.product_id AND p.card->>'url' IS DISTINCT FROM a.url;

CREATE UNIQUE INDEX catalog_products_offer_url_idx
    ON catalog_products (tenant_id, lower(card->>'url')) WHERE NOT deleted;

CREATE TABLE catalog_offer_url_history (
    tenant_id text NOT NULL,
    url text NOT NULL,
    product_id text NOT NULL,
    PRIMARY KEY (tenant_id, url),
    FOREIGN KEY (tenant_id, product_id) REFERENCES catalog_products (tenant_id, product_id) ON DELETE CASCADE
);
CREATE INDEX catalog_offer_url_history_product_idx ON catalog_offer_url_history (tenant_id, product_id);

-- +goose StatementBegin
CREATE FUNCTION marketplace_offer_url_lock_key(shop text) RETURNS bigint
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT hashtextextended(shop, 98)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION assign_marketplace_offer_url() RETURNS trigger LANGUAGE plpgsql AS $$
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
CREATE TRIGGER assign_marketplace_offer_url BEFORE INSERT OR UPDATE OF card ON catalog_products
    FOR EACH ROW EXECUTE FUNCTION assign_marketplace_offer_url();

-- +goose StatementBegin
CREATE FUNCTION remember_marketplace_offer_url() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO catalog_offer_url_history (tenant_id, url, product_id)
    VALUES (OLD.tenant_id, lower(OLD.card->>'url'), OLD.product_id)
    ON CONFLICT (tenant_id, url) DO UPDATE SET product_id = EXCLUDED.product_id
    WHERE catalog_offer_url_history.product_id <> EXCLUDED.product_id;

    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER remember_marketplace_offer_url AFTER UPDATE OF card ON catalog_products
    FOR EACH ROW WHEN (OLD.card->>'url' IS NOT NULL AND OLD.card->>'url' IS DISTINCT FROM NEW.card->>'url')
    EXECUTE FUNCTION remember_marketplace_offer_url();

-- Адрес входит в дельту сводки из уже прочитанного снимка товара.
ALTER TABLE store_summary_products ADD COLUMN url text NOT NULL DEFAULT '';
UPDATE store_summary_products s
SET url = p.card->>'url'
FROM catalog_products p
WHERE s.tenant_id = p.tenant_id AND s.product_id = p.product_id
  AND s.visible AND p.card->>'url' IS NOT NULL;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_summary_product(p catalog_products, allowed boolean)
RETURNS store_summary_products LANGUAGE sql IMMUTABLE AS $$
 SELECT p.tenant_id, p.product_id,
  CASE WHEN NOT p.deleted AND p.card->'marketplace'->>'published' = 'true'
   THEN COALESCE(p.card->'marketplace'->>'categoryId', '') END,
  CASE WHEN candidate THEN COALESCE(p.card->'publication'->>'categoryId', '') END,
  CASE WHEN candidate THEN p.price END,
  visible,
  CASE WHEN visible THEN COALESCE(p.card->>'name', '') ELSE '' END,
  CASE WHEN visible THEN COALESCE(p.card->>'image', '') ELSE '' END,
  CASE WHEN visible THEN p.store_ranked_at ELSE '-infinity'::timestamptz END,
  CASE WHEN visible THEN p.store_ranked_revision ELSE 0 END,
  CASE WHEN visible THEN p.sales_count ELSE 0 END,
  CASE WHEN NOT visible THEN '' WHEN COALESCE(p.card->>'variantsId', '') = '' THEN 'product:' || p.product_id
   ELSE 'variants:' || (p.card->>'variantsId') END,
  CASE WHEN visible THEN p.average_rating ELSE 0 END,
  CASE WHEN visible THEN p.ratings_count ELSE 0 END,
  CASE WHEN visible THEN COALESCE(p.card->>'url', '') ELSE '' END
 FROM LATERAL (
  SELECT NOT p.deleted AND p.price IS NOT NULL AND (p.card->'publication'->>'published' = 'true') IS TRUE AS candidate
 ) c, LATERAL (
  SELECT candidate AND (p.card->>'visible' = 'true') IS TRUE AND allowed AS visible
 ) v
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION record_store_summary_product() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 before store_summary_products;
 after store_summary_products;
BEGIN
 IF TG_OP = 'DELETE' THEN
  before := store_summary_product(OLD, true);
  IF before.raw_category IS NOT NULL OR before.price IS NOT NULL THEN
   PERFORM stage_store_summary_change(OLD.tenant_id, OLD.product_id);
  END IF;
  RETURN OLD;
 END IF;
 IF TG_OP = 'UPDATE' THEN
  -- Для сравнения вклада сохраняем порядок, присвоенный при его последнем изменении.
  NEW.store_ranked_at := OLD.store_ranked_at;
  NEW.store_ranked_revision := OLD.store_ranked_revision;
  before := store_summary_product(OLD, true);
 END IF;
 after := store_summary_product(NEW, true);
 IF after IS NOT DISTINCT FROM before THEN
  RETURN NEW;
 END IF;
 -- Сам адрес не меняет порядок плиток.
 IF TG_OP = 'UPDATE' THEN
  before.url := after.url;
 END IF;
 IF after IS DISTINCT FROM before THEN
  NEW.store_ranked_at := NEW.projected_at;
  NEW.store_ranked_revision := NEW.revision;
 END IF;

 IF after.raw_category IS NOT NULL OR after.price IS NOT NULL
  OR before.raw_category IS NOT NULL OR before.price IS NOT NULL THEN
  PERFORM stage_store_summary_change(NEW.tenant_id, NEW.product_id);
 END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION save_store_summary_products(shop text, deltas store_summary_delta[]) RETURNS void LANGUAGE sql AS $$
 DELETE FROM store_summary_products p
  USING unnest(deltas) d
  WHERE p.tenant_id = shop AND p.product_id = d.product_id
   AND (d.after).raw_category IS NULL AND (d.after).price IS NULL;

 INSERT INTO store_summary_products SELECT (d.after).* FROM unnest(deltas) d
  WHERE (d.after).raw_category IS NOT NULL OR (d.after).price IS NOT NULL
  ON CONFLICT (tenant_id, product_id) DO UPDATE
  SET raw_category = EXCLUDED.raw_category,
   category = EXCLUDED.category,
   price = EXCLUDED.price,
   visible = EXCLUDED.visible,
   name = EXCLUDED.name,
   image = EXCLUDED.image,
   ranked_at = EXCLUDED.ranked_at,
   ranked_revision = EXCLUDED.ranked_revision,
   sales = EXCLUDED.sales,
   rating_group = EXCLUDED.rating_group,
   rating = EXCLUDED.rating,
   ratings = EXCLUDED.ratings,
   url = EXCLUDED.url;
$$;
-- +goose StatementEnd

-- Изменение адреса в выдаче должно инвалидировать кеш готовой плитки.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION invalidate_store_card_cache() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE list_version bigint;
BEGIN
 IF TG_OP = 'UPDATE' AND OLD.public = NEW.public AND OLD.page_public = NEW.page_public
  AND OLD.cache_signature = NEW.cache_signature
  AND jsonb_path_query_array(OLD.card, '$.products[*].url')
   IS NOT DISTINCT FROM jsonb_path_query_array(NEW.card, '$.products[*].url')
  AND (OLD.card - ARRAY['offers', 'fromPrice', 'rating', 'products'])
   IS NOT DISTINCT FROM (NEW.card - ARRAY['offers', 'fromPrice', 'rating', 'products'])
  AND OLD.header->'categories' IS NOT DISTINCT FROM NEW.header->'categories' THEN
  RETURN NULL;
 END IF;
 UPDATE store_card_cache_generation SET version = version + 1 WHERE id = 1 RETURNING version INTO list_version;
 -- Начальная версия тоже монотонна: откат/повтор миграции не оживляет прежний ключ магазина.
 INSERT INTO store_card_cache_versions (tenant_id, version)
 VALUES (CASE WHEN TG_OP = 'DELETE' THEN OLD.tenant_id ELSE NEW.tenant_id END, list_version)
 ON CONFLICT (tenant_id) DO UPDATE SET version = store_card_cache_versions.version + 1;
 RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- Каталог уже выбран для каждой плитки; миграция дополняет сохранённые списки по их ключам.
-- +goose StatementBegin
CREATE FUNCTION product_urls_in_store_summary(shop text, products jsonb) RETURNS jsonb
LANGUAGE sql STABLE STRICT AS $$
    SELECT COALESCE(jsonb_agg(item || jsonb_build_object('url', COALESCE(p.card->>'url', '')) ORDER BY n), '[]')
    FROM jsonb_array_elements(products) WITH ORDINALITY AS items(item, n)
    LEFT JOIN catalog_products p ON p.tenant_id = shop AND p.product_id = item->>'productId'
$$;
-- +goose StatementEnd
UPDATE store_cards
SET card = jsonb_set(card, '{products}', product_urls_in_store_summary(tenant_id, card->'products')),
    summary = jsonb_set(summary, '{products}', product_urls_in_store_summary(tenant_id, summary->'products'))
WHERE jsonb_typeof(card->'products') = 'array' AND jsonb_array_length(card->'products') > 0
  AND jsonb_typeof(summary->'products') = 'array';
DROP FUNCTION product_urls_in_store_summary(text, jsonb);

-- +goose Down
ALTER TABLE store_summary_products DROP COLUMN url;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_summary_product(p catalog_products, allowed boolean)
RETURNS store_summary_products LANGUAGE sql IMMUTABLE AS $$
 SELECT p.tenant_id, p.product_id,
  CASE WHEN NOT p.deleted AND p.card->'marketplace'->>'published' = 'true'
   THEN COALESCE(p.card->'marketplace'->>'categoryId', '') END,
  CASE WHEN candidate THEN COALESCE(p.card->'publication'->>'categoryId', '') END,
  CASE WHEN candidate THEN p.price END,
  visible,
  CASE WHEN visible THEN COALESCE(p.card->>'name', '') ELSE '' END,
  CASE WHEN visible THEN COALESCE(p.card->>'image', '') ELSE '' END,
  CASE WHEN visible THEN p.store_ranked_at ELSE '-infinity'::timestamptz END,
  CASE WHEN visible THEN p.store_ranked_revision ELSE 0 END,
  CASE WHEN visible THEN p.sales_count ELSE 0 END,
  CASE WHEN NOT visible THEN '' WHEN COALESCE(p.card->>'variantsId', '') = '' THEN 'product:' || p.product_id
   ELSE 'variants:' || (p.card->>'variantsId') END,
  CASE WHEN visible THEN p.average_rating ELSE 0 END,
  CASE WHEN visible THEN p.ratings_count ELSE 0 END
 FROM LATERAL (
  SELECT NOT p.deleted AND p.price IS NOT NULL AND (p.card->'publication'->>'published' = 'true') IS TRUE AS candidate
 ) c, LATERAL (
  SELECT candidate AND (p.card->>'visible' = 'true') IS TRUE AND allowed AS visible
 ) v
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION record_store_summary_product() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 before store_summary_products;
 after store_summary_products;
BEGIN
 IF TG_OP = 'DELETE' THEN
  before := store_summary_product(OLD, true);
  IF before.raw_category IS NOT NULL OR before.price IS NOT NULL THEN
   PERFORM stage_store_summary_change(OLD.tenant_id, OLD.product_id);
  END IF;
  RETURN OLD;
 END IF;
 IF TG_OP = 'UPDATE' THEN
  -- Для сравнения вклада сохраняем порядок, присвоенный при его последнем изменении.
  NEW.store_ranked_at := OLD.store_ranked_at;
  NEW.store_ranked_revision := OLD.store_ranked_revision;
  before := store_summary_product(OLD, true);
 END IF;
 after := store_summary_product(NEW, true);
 IF after IS NOT DISTINCT FROM before THEN
  RETURN NEW;
 END IF;
 NEW.store_ranked_at := NEW.projected_at;
 NEW.store_ranked_revision := NEW.revision;

 IF after.raw_category IS NOT NULL OR after.price IS NOT NULL
  OR before.raw_category IS NOT NULL OR before.price IS NOT NULL THEN
  PERFORM stage_store_summary_change(NEW.tenant_id, NEW.product_id);
 END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION save_store_summary_products(shop text, deltas store_summary_delta[]) RETURNS void LANGUAGE sql AS $$
 DELETE FROM store_summary_products p
  USING unnest(deltas) d
  WHERE p.tenant_id = shop AND p.product_id = d.product_id
   AND (d.after).raw_category IS NULL AND (d.after).price IS NULL;

 INSERT INTO store_summary_products SELECT (d.after).* FROM unnest(deltas) d
  WHERE (d.after).raw_category IS NOT NULL OR (d.after).price IS NOT NULL
  ON CONFLICT (tenant_id, product_id) DO UPDATE
  SET raw_category = EXCLUDED.raw_category,
   category = EXCLUDED.category,
   price = EXCLUDED.price,
   visible = EXCLUDED.visible,
   name = EXCLUDED.name,
   image = EXCLUDED.image,
   ranked_at = EXCLUDED.ranked_at,
   ranked_revision = EXCLUDED.ranked_revision,
   sales = EXCLUDED.sales,
   rating_group = EXCLUDED.rating_group,
   rating = EXCLUDED.rating,
   ratings = EXCLUDED.ratings;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION invalidate_store_card_cache() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE list_version bigint;
BEGIN
 IF TG_OP = 'UPDATE' AND OLD.public = NEW.public AND OLD.page_public = NEW.page_public
  AND OLD.cache_signature = NEW.cache_signature
  AND (OLD.card - ARRAY['offers', 'fromPrice', 'rating', 'products'])
   IS NOT DISTINCT FROM (NEW.card - ARRAY['offers', 'fromPrice', 'rating', 'products'])
  AND OLD.header->'categories' IS NOT DISTINCT FROM NEW.header->'categories' THEN
  RETURN NULL;
 END IF;
 UPDATE store_card_cache_generation SET version = version + 1 WHERE id = 1 RETURNING version INTO list_version;
 -- Начальная версия тоже монотонна: откат/повтор миграции не оживляет прежний ключ магазина.
 INSERT INTO store_card_cache_versions (tenant_id, version)
 VALUES (CASE WHEN TG_OP = 'DELETE' THEN OLD.tenant_id ELSE NEW.tenant_id END, list_version)
 ON CONFLICT (tenant_id) DO UPDATE SET version = store_card_cache_versions.version + 1;
 RETURN NULL;
END;
$$;
-- +goose StatementEnd

DROP TRIGGER remember_marketplace_offer_url ON catalog_products;
DROP FUNCTION remember_marketplace_offer_url();
DROP TRIGGER assign_marketplace_offer_url ON catalog_products;
DROP FUNCTION assign_marketplace_offer_url();
DROP FUNCTION marketplace_offer_url_lock_key(text);
DROP TABLE catalog_offer_url_history;
DROP INDEX catalog_products_offer_url_idx;
DROP FUNCTION marketplace_offer_url_base(jsonb, text);
DROP FUNCTION marketplace_product_slug(text);
