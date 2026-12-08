-- +goose Up
ALTER TABLE catalog_products ADD COLUMN stock_revision bigint NOT NULL DEFAULT 0 CHECK (stock_revision >= 0);
ALTER TABLE offers
 ADD COLUMN sales_count bigint,
 ADD COLUMN stock_revision bigint NOT NULL DEFAULT 0 CHECK (stock_revision >= 0);

CREATE TABLE offer_first_publications (
 tenant_id text NOT NULL,
 product_id text NOT NULL,
 published_at timestamptz NOT NULL,
 PRIMARY KEY (tenant_id, product_id),
 FOREIGN KEY (tenant_id, product_id) REFERENCES catalog_products (tenant_id, product_id) ON DELETE CASCADE
);

-- Для существующей публикации доступна лишь нижняя оценка по текущим записям.
-- Включаем и скрытые предложения, у которых сохранилась публикация или допуск.
INSERT INTO offer_first_publications (tenant_id, product_id, published_at)
 SELECT p.tenant_id, p.product_id, LEAST(p.projected_at, p.updated_at, v.updated_at)
 FROM catalog_products p LEFT JOIN moderation_verdicts v USING (tenant_id, product_id)
 WHERE NOT p.deleted AND (p.card->'publication'->>'published' = 'true' OR v.status = 'allowed');

ALTER TABLE store_summary_ratings ADD COLUMN sales bigint NOT NULL DEFAULT 0;
ALTER TABLE store_cards ADD COLUMN sales bigint NOT NULL DEFAULT 0;

INSERT INTO store_summary_ratings (tenant_id, weight, ratings, card_version, sales)
 SELECT tenant_id, 0, 0, 0, sum(sales) FROM store_summary_products GROUP BY tenant_id
 ON CONFLICT (tenant_id) DO UPDATE SET sales = EXCLUDED.sales;
UPDATE store_cards c SET sales = r.sales FROM store_summary_ratings r WHERE r.tenant_id = c.tenant_id;

DROP INDEX store_cards_public;
CREATE INDEX store_cards_public ON store_cards (sales DESC, offers DESC, name, tenant_id) WHERE public;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION apply_store_summary_changes(shop text, batch_size integer) RETURNS integer LANGUAGE plpgsql AS $$
DECLARE
 deltas store_summary_delta[];
 products text[] := take_store_summary_changes(shop, batch_size);
 consumed integer := cardinality(products);
 groups text[];
 old_weight numeric := 0;
 weight_delta numeric := 0;
 old_ratings bigint := 0;
 ratings_delta bigint := 0;
 card_changed boolean;
 sales_delta bigint;
BEGIN
 SELECT array_agg(ROW(k.product_id, old.value, new.value)::store_summary_delta)
 INTO deltas FROM (SELECT DISTINCT unnest(products) AS product_id) k
 LEFT JOIN LATERAL (
  SELECT p AS value FROM store_summary_products p
  WHERE p.tenant_id = shop AND p.product_id = k.product_id LIMIT 1
 ) old ON true
 LEFT JOIN LATERAL (
  SELECT store_summary_product(p, EXISTS (
   SELECT 1 FROM moderation_verdicts v
   WHERE v.tenant_id = shop AND v.product_id = k.product_id AND v.status = 'allowed'
  )) AS value
  FROM catalog_products p WHERE p.tenant_id = shop AND p.product_id = k.product_id LIMIT 1
 ) new ON true
 WHERE old.value IS DISTINCT FROM new.value;

 IF deltas IS NULL THEN
  RETURN consumed;
 END IF;

 PERFORM apply_store_summary_counts(shop, deltas);

 SELECT array_agg(DISTINCT g.id) INTO groups
 FROM unnest(deltas) d
 CROSS JOIN LATERAL (VALUES
  (CASE WHEN (d.before).visible THEN (d.before).rating_group END),
  (CASE WHEN (d.after).visible THEN (d.after).rating_group END)
 ) g(id)
 WHERE g.id IS NOT NULL AND ROW((d.before).visible, (d.before).rating_group, (d.before).rating, (d.before).ratings)
  IS DISTINCT FROM ROW((d.after).visible, (d.after).rating_group, (d.after).rating, (d.after).ratings);
 IF groups IS NOT NULL THEN
  SELECT r.weight, r.ratings INTO old_weight, old_ratings FROM store_summary_rating(shop, groups) r;
 END IF;

 PERFORM save_store_summary_products(shop, deltas);

 IF groups IS NOT NULL THEN
  SELECT r.weight - old_weight, r.ratings - old_ratings INTO weight_delta, ratings_delta
  FROM store_summary_rating(shop, groups) r;
 END IF;

 SELECT EXISTS (
  SELECT 1 FROM unnest(deltas) d
  WHERE ROW(CASE WHEN (d.before).visible THEN (d.before).name END,
   CASE WHEN (d.before).visible THEN (d.before).image END, CASE WHEN (d.before).visible THEN (d.before).category END)
  IS DISTINCT FROM ROW(CASE WHEN (d.after).visible THEN (d.after).name END,
   CASE WHEN (d.after).visible THEN (d.after).image END, CASE WHEN (d.after).visible THEN (d.after).category END)
 ) INTO card_changed;

 SELECT sum(COALESCE((d.after).sales, 0) - COALESCE((d.before).sales, 0))
 INTO sales_delta FROM unnest(deltas) d;

 IF card_changed OR weight_delta <> 0 OR ratings_delta <> 0 OR sales_delta <> 0 THEN
  INSERT INTO store_summary_ratings (tenant_id, weight, ratings, card_version, sales)
  VALUES (shop, weight_delta, ratings_delta, card_changed::integer, sales_delta)
  ON CONFLICT (tenant_id) DO UPDATE
  SET weight = store_summary_ratings.weight + EXCLUDED.weight,
   ratings = store_summary_ratings.ratings + EXCLUDED.ratings,
   card_version = store_summary_ratings.card_version + EXCLUDED.card_version,
   sales = store_summary_ratings.sales + EXCLUDED.sales;
 END IF;

 RETURN consumed;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION apply_store_summary_changes(shop text, batch_size integer) RETURNS integer LANGUAGE plpgsql AS $$
DECLARE
 deltas store_summary_delta[];
 products text[] := take_store_summary_changes(shop, batch_size);
 consumed integer := cardinality(products);
 groups text[];
 old_weight numeric := 0;
 weight_delta numeric := 0;
 old_ratings bigint := 0;
 ratings_delta bigint := 0;
 card_changed boolean;
BEGIN
 SELECT array_agg(ROW(k.product_id, old.value, new.value)::store_summary_delta)
 INTO deltas FROM (SELECT DISTINCT unnest(products) AS product_id) k
 LEFT JOIN LATERAL (
  SELECT p AS value FROM store_summary_products p
  WHERE p.tenant_id = shop AND p.product_id = k.product_id LIMIT 1
 ) old ON true
 LEFT JOIN LATERAL (
  SELECT store_summary_product(p, EXISTS (
   SELECT 1 FROM moderation_verdicts v
   WHERE v.tenant_id = shop AND v.product_id = k.product_id AND v.status = 'allowed'
  )) AS value
  FROM catalog_products p WHERE p.tenant_id = shop AND p.product_id = k.product_id LIMIT 1
 ) new ON true
 WHERE old.value IS DISTINCT FROM new.value;

 IF deltas IS NULL THEN
  RETURN consumed;
 END IF;

 PERFORM apply_store_summary_counts(shop, deltas);

 SELECT array_agg(DISTINCT g.id) INTO groups
 FROM unnest(deltas) d
 CROSS JOIN LATERAL (VALUES
  (CASE WHEN (d.before).visible THEN (d.before).rating_group END),
  (CASE WHEN (d.after).visible THEN (d.after).rating_group END)
 ) g(id)
 WHERE g.id IS NOT NULL AND ROW((d.before).visible, (d.before).rating_group, (d.before).rating, (d.before).ratings)
  IS DISTINCT FROM ROW((d.after).visible, (d.after).rating_group, (d.after).rating, (d.after).ratings);
 IF groups IS NOT NULL THEN
  SELECT r.weight, r.ratings INTO old_weight, old_ratings FROM store_summary_rating(shop, groups) r;
 END IF;

 PERFORM save_store_summary_products(shop, deltas);

 IF groups IS NOT NULL THEN
  SELECT r.weight - old_weight, r.ratings - old_ratings INTO weight_delta, ratings_delta
  FROM store_summary_rating(shop, groups) r;
 END IF;

 SELECT EXISTS (
  SELECT 1 FROM unnest(deltas) d
  WHERE ROW(CASE WHEN (d.before).visible THEN (d.before).name END,
   CASE WHEN (d.before).visible THEN (d.before).image END, CASE WHEN (d.before).visible THEN (d.before).category END)
  IS DISTINCT FROM ROW(CASE WHEN (d.after).visible THEN (d.after).name END,
   CASE WHEN (d.after).visible THEN (d.after).image END, CASE WHEN (d.after).visible THEN (d.after).category END)
 ) INTO card_changed;

 IF card_changed OR weight_delta <> 0 OR ratings_delta <> 0 THEN
  INSERT INTO store_summary_ratings (tenant_id, weight, ratings, card_version)
  VALUES (shop, weight_delta, ratings_delta, card_changed::integer)
  ON CONFLICT (tenant_id) DO UPDATE
  SET weight = store_summary_ratings.weight + EXCLUDED.weight,
   ratings = store_summary_ratings.ratings + EXCLUDED.ratings,
   card_version = store_summary_ratings.card_version + EXCLUDED.card_version;
 END IF;

 RETURN consumed;
END;
$$;
-- +goose StatementEnd

DROP INDEX store_cards_public;
CREATE INDEX store_cards_public ON store_cards (offers DESC, name, tenant_id) WHERE public;
ALTER TABLE store_cards DROP COLUMN sales;
ALTER TABLE store_summary_ratings DROP COLUMN sales;
DROP TABLE offer_first_publications;
ALTER TABLE offers DROP COLUMN sales_count, DROP COLUMN stock_revision;
ALTER TABLE catalog_products DROP COLUMN stock_revision;
