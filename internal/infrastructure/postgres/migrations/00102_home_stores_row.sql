-- +goose Up
-- Рекламный ряд главной вмещает пять магазинов. Лимит, который оператор уже менял, не трогаем.
UPDATE promotion_placements SET slot_limit = 5 WHERE code = 'home_stores' AND version = 1;
-- +goose Down
UPDATE promotion_placements SET slot_limit = 1 WHERE code = 'home_stores' AND version = 1;
