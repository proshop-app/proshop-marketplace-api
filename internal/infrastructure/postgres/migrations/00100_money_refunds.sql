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
    external_checkout_id text,
    paid_lines jsonb,
    amount bigint NOT NULL DEFAULT 0 CHECK (amount >= 0),
    outbound bigint NOT NULL DEFAULT 0 CHECK (outbound >= 0 AND outbound <= amount),
    assigned bigint NOT NULL DEFAULT 0 CHECK (assigned >= 0 AND assigned <= amount),
    reserved bigint NOT NULL DEFAULT 0 CHECK (reserved >= 0),
    succeeded bigint NOT NULL DEFAULT 0 CHECK (succeeded >= 0),
    blocked boolean NOT NULL DEFAULT false,
    kind text NOT NULL DEFAULT '',
    accepted jsonb,
    pending_count integer NOT NULL DEFAULT 0,
    pending_known bigint NOT NULL DEFAULT 0,
    pending_unknown_count integer NOT NULL DEFAULT 0,
    failed_count integer NOT NULL DEFAULT 0,
    failed_known bigint NOT NULL DEFAULT 0,
    failed_unknown_count integer NOT NULL DEFAULT 0,
    not_required_count integer NOT NULL DEFAULT 0,
    summary_at timestamptz,
    confirmed boolean NOT NULL DEFAULT false,
    version bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (purchase_id, tenant_id),
    UNIQUE (tenant_id, order_id),
    FOREIGN KEY (purchase_id, tenant_id) REFERENCES checkout_groups(checkout_id, tenant_id) ON DELETE CASCADE,
    CHECK ((payment_id IS NULL) = (paid_lines IS NULL)),
    CHECK ((payment_id IS NULL) = (external_checkout_id IS NULL)),
    CHECK (payment_id IS NOT NULL OR amount = 0),
    -- Вычитание не переполняет bigint при сложении двух положительных счётчиков.
    CHECK (reserved <= amount - succeeded),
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
    created_at timestamptz NOT NULL,
    failure_code text NOT NULL DEFAULT '',
    receipt_status text NOT NULL DEFAULT '',
    succeeded_at timestamptz,
    attempt_no integer NOT NULL DEFAULT 0,
    external_checkout_id text NOT NULL,
    fact_at timestamptz NOT NULL,
    accepted_items jsonb,
    confirmed_by text NOT NULL DEFAULT '',
    confirmed_at timestamptz,
    outbound_shipment_id text NOT NULL DEFAULT '',
    carrier text NOT NULL DEFAULT '',
    event_id text NOT NULL,
    source_revision bigint NOT NULL,
    calculation_version integer,
    amount bigint CHECK (amount >= 0),
    goods bigint CHECK (goods >= 0),
    outbound bigint CHECK (outbound >= 0),
    ranges jsonb,
    CHECK (
        (calculation_version IS NULL AND amount IS NULL AND goods IS NULL AND outbound IS NULL) OR
        (calculation_version IS NOT NULL AND amount IS NOT NULL AND goods IS NOT NULL AND outbound IS NOT NULL
            AND goods = amount - outbound)
    ),
    delivery text NOT NULL DEFAULT 'pending',
    failure_changed_at timestamptz,
    UNIQUE (purchase_id, tenant_id, kind, basis_id),
    FOREIGN KEY (purchase_id, tenant_id) REFERENCES money_refund_shares(purchase_id, tenant_id) ON DELETE CASCADE
);

-- Курсорный список оператора со state=all.
CREATE INDEX money_refunds_page ON money_refunds (updated_at DESC, id DESC);
-- Список оператора с фильтрами state и tenant_id, подсчёт отказов в /operator/updates.
CREATE INDEX money_refunds_state_tenant ON money_refunds (state, tenant_id, updated_at DESC, id DESC);
-- Список оператора по умолчанию: отказы, сверка и просроченные активные стадии.
CREATE INDEX money_refunds_attention ON money_refunds (updated_at DESC, id DESC)
    WHERE state = 'failed' OR stage IN ('reconciling', 'checking_payment', 'sending', 'provider_processing', 'queued');
-- Будящие задачи при подтверждении ранее ожидавшей доли (confirmMoneyShares).
CREATE INDEX money_refunds_payment_wait ON money_refunds (purchase_id, tenant_id)
    WHERE state = 'pending' AND stage IN ('checking_payment', 'reconciling');
-- Курсор изменения числа отказов в /operator/updates.
CREATE INDEX money_refunds_failure_changed ON money_refunds (failure_changed_at DESC)
    WHERE failure_changed_at IS NOT NULL;

CREATE TABLE money_refund_attempts (
    refund_id uuid NOT NULL REFERENCES money_refunds(id) ON DELETE CASCADE,
    attempt_no integer NOT NULL,
    attempt_key text NOT NULL UNIQUE,
    provider_id text UNIQUE,
    request_digest text NOT NULL,
    state text NOT NULL,
    started_at timestamptz NOT NULL,
    checked_at timestamptz,
    request jsonb NOT NULL,
    result jsonb NOT NULL,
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
