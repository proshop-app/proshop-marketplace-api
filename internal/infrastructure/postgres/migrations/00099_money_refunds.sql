-- +goose Up
ALTER TABLE processed_events ADD COLUMN money_refund_digest text;

CREATE TABLE marketplace_payments (
    id uuid PRIMARY KEY REFERENCES checkouts(id) ON DELETE CASCADE,
    currency text NOT NULL CHECK (currency = 'RUB'),
    mode text NOT NULL CHECK (mode = 'test')
);

CREATE TABLE money_refund_shares (
    purchase_id uuid NOT NULL,
    tenant_id text NOT NULL,
    order_id text NOT NULL,
    payment_id uuid REFERENCES marketplace_payments(id) ON DELETE CASCADE,
    payment jsonb,
    confirmed boolean NOT NULL DEFAULT false,
    version bigint NOT NULL DEFAULT 0,
    ledger jsonb NOT NULL DEFAULT '{}',
    PRIMARY KEY (purchase_id, tenant_id),
    UNIQUE (tenant_id, order_id),
    FOREIGN KEY (purchase_id, tenant_id) REFERENCES checkout_groups(checkout_id, tenant_id) ON DELETE CASCADE,
    CHECK ((payment_id IS NULL) = (payment IS NULL)),
    CHECK (NOT confirmed OR payment_id IS NOT NULL)
);

CREATE TABLE money_refunds (
    id uuid PRIMARY KEY,
    purchase_id uuid NOT NULL,
    tenant_id text NOT NULL,
    order_id text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('receipt', 'unclaimed')),
    basis_id text NOT NULL,
    digest text NOT NULL,
    state text NOT NULL CHECK (state IN ('pending', 'failed', 'succeeded', 'not_required')),
    stage text NOT NULL DEFAULT '',
    version bigint NOT NULL,
    next_check_at timestamptz,
    updated_at timestamptz NOT NULL,
    operation jsonb NOT NULL,
    buyer_view jsonb NOT NULL,
    delivery text NOT NULL DEFAULT 'pending',
    failure_changed_at timestamptz,
    UNIQUE (purchase_id, tenant_id, kind, basis_id),
    FOREIGN KEY (purchase_id, tenant_id) REFERENCES money_refund_shares(purchase_id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX money_refunds_page ON money_refunds (updated_at DESC, id DESC);
CREATE INDEX money_refunds_tenant_page ON money_refunds (tenant_id, updated_at DESC, id DESC);
CREATE INDEX money_refunds_state_page ON money_refunds (state, updated_at DESC, id DESC);
CREATE INDEX money_refunds_tenant_state ON money_refunds (tenant_id, state, updated_at DESC, id DESC);
CREATE INDEX money_refunds_attention ON money_refunds (updated_at DESC, id DESC)
    WHERE state = 'failed' OR stage IN ('reconciling', 'checking_payment', 'sending', 'provider_processing', 'queued');
CREATE INDEX money_refunds_tenant_attention ON money_refunds (tenant_id, updated_at DESC, id DESC)
    WHERE state = 'failed' OR stage IN ('reconciling', 'checking_payment', 'sending', 'provider_processing', 'queued');
CREATE INDEX money_refunds_payment_wait ON money_refunds (purchase_id, tenant_id)
    WHERE state = 'pending' AND stage IN ('checking_payment', 'reconciling');
CREATE INDEX money_refunds_checks ON money_refunds (state, next_check_at, id) WHERE next_check_at IS NOT NULL;
CREATE INDEX money_refunds_failed ON money_refunds (id) WHERE state = 'failed';
CREATE INDEX money_refunds_failure_changed ON money_refunds (failure_changed_at DESC)
    WHERE failure_changed_at IS NOT NULL;

CREATE TABLE money_refund_attempts (
    refund_id uuid NOT NULL REFERENCES money_refunds(id) ON DELETE CASCADE,
    attempt_no integer NOT NULL,
    attempt_key text NOT NULL UNIQUE,
    provider_id text UNIQUE,
    attempt jsonb NOT NULL,
    PRIMARY KEY (refund_id, attempt_no)
);

CREATE TABLE money_refund_commands (
    id uuid PRIMARY KEY,
    refund_id uuid NOT NULL REFERENCES money_refunds(id) ON DELETE CASCADE,
    expected_version bigint NOT NULL,
    actor text NOT NULL,
    accepted_version bigint NOT NULL,
    accepted_at timestamptz NOT NULL
);

-- Журнал тестовой кассы хранится отдельно от транзакции выплаты.
CREATE TABLE test_cash_refunds (
    attempt_key text PRIMARY KEY,
    provider_id text NOT NULL UNIQUE,
    purchase_id uuid NOT NULL,
    tenant_id text NOT NULL,
    request jsonb NOT NULL,
    result jsonb NOT NULL
);
CREATE TABLE test_cash_refund_shares (
    purchase_id uuid NOT NULL,
    tenant_id text NOT NULL,
    amount bigint NOT NULL CHECK (amount >= 0),
    spent bigint NOT NULL CHECK (spent >= 0 AND spent <= amount),
    PRIMARY KEY (purchase_id, tenant_id)
);

-- +goose Down
DROP TABLE test_cash_refund_shares;
DROP TABLE test_cash_refunds;
DROP TABLE money_refund_commands;
DROP TABLE money_refund_attempts;
DROP TABLE money_refunds;
DROP TABLE money_refund_shares;
DROP TABLE marketplace_payments;
ALTER TABLE processed_events DROP COLUMN money_refund_digest;
