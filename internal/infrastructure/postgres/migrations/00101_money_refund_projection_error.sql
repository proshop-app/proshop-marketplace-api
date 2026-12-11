-- +goose Up
ALTER TABLE money_refunds ADD COLUMN projection_error text;

-- +goose Down
ALTER TABLE money_refunds DROP COLUMN projection_error;
