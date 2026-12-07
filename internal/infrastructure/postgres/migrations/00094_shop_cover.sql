-- +goose Up
-- Обложка живёт рядом с логотипом в существующем JSONB снимке.
UPDATE participants
 SET store_card = jsonb_set(store_card, '{profile,cover}', 'null'::jsonb)
 WHERE jsonb_typeof(store_card->'profile') = 'object'
   AND store_card #> '{profile,cover}' IS NULL;

-- +goose Down
UPDATE participants
 SET store_card = jsonb_set(store_card #- '{profile,cover}', '{hidden}',
  jsonb_path_query_array(store_card, '$.hidden[*] ? (@.key != "cover")'))
 WHERE store_card #> '{profile,cover}' IS NOT NULL;

UPDATE store_cards
 SET header = header - 'cover',
 summary = jsonb_set(summary, '{hidden}', jsonb_path_query_array(summary, '$.hidden[*] ? (@.key != "cover")'))
 WHERE header ? 'cover';
