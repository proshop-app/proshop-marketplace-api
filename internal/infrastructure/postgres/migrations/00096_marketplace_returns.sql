-- +goose Up
CREATE TABLE return_submissions (
    purchase_id uuid NOT NULL REFERENCES checkouts(id) ON DELETE CASCADE,
    client_key uuid NOT NULL,
    digest bytea NOT NULL,
    PRIMARY KEY (purchase_id, client_key)
);

CREATE TABLE marketplace_returns (
    tenant_id text NOT NULL,
    id uuid NOT NULL,
    purchase_id uuid NOT NULL REFERENCES checkouts(id) ON DELETE CASCADE,
    details jsonb NOT NULL DEFAULT '{}',
    snapshot jsonb,
    revision bigint NOT NULL DEFAULT 0,
    deadline_at timestamptz,
    open_dispute boolean NOT NULL DEFAULT false,
    PRIMARY KEY (tenant_id, id),
    CHECK ((revision = 0 AND snapshot IS NULL AND deadline_at IS NULL AND NOT open_dispute)
        OR (revision > 0 AND snapshot IS NOT NULL AND deadline_at IS NOT NULL))
);

CREATE INDEX marketplace_returns_purchase ON marketplace_returns (purchase_id, deadline_at, id, tenant_id);
CREATE INDEX marketplace_returns_disputes ON marketplace_returns (deadline_at, id, tenant_id) WHERE open_dispute;

-- +goose Down
DROP TABLE marketplace_returns;
DROP TABLE return_submissions;
