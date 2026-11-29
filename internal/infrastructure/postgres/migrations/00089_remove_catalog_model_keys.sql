-- +goose Up
DROP INDEX catalog_products_model_key;
UPDATE catalog_products SET card=card-'modelKey'-'modelKeySource' WHERE card ?| ARRAY['modelKey','modelKeySource'];
ALTER TABLE catalog_products DROP COLUMN model_key, DROP COLUMN model_key_source;

-- +goose Down
ALTER TABLE catalog_products
    ADD COLUMN model_key text GENERATED ALWAYS AS (NULLIF(card->>'modelKey', '')) STORED,
    ADD COLUMN model_key_source text GENERATED ALWAYS AS (NULLIF(card->>'modelKeySource', '')) STORED;
CREATE INDEX catalog_products_model_key ON catalog_products (model_key) WHERE model_key IS NOT NULL;
