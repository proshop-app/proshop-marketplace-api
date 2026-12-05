-- +goose Up
CREATE TABLE reference.candidate_receipts (
    tenant_id text NOT NULL REFERENCES tenants (tenant_id) ON DELETE CASCADE,
    request_id text NOT NULL CHECK (request_id ~ '^[0-9a-f]{64}$'),
    key text NOT NULL CHECK (key <> ''),
    -- Квитанция сохраняет выданный ID, в том числе после отката записи из поставки.
    entry_id uuid NOT NULL,
    PRIMARY KEY (tenant_id, request_id)
);

-- +goose Down
DROP TABLE reference.candidate_receipts;
