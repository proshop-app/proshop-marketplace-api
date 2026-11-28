package postgres

const (
	// Вычисляемые колонки повторяют ComposeOffer; остаток не ограничивает видимость.
	visibleOfferSQL = `p.on_sale AND p.price IS NOT NULL
        AND pa.enabled AND pa.delivery_valid AND t.status = 'active' AND mv.status = 'allowed'`
	visibleOfferJoinsSQL = `JOIN participants pa ON pa.tenant_id = p.tenant_id
        JOIN tenants t ON t.tenant_id = p.tenant_id
        JOIN moderation_verdicts mv ON mv.tenant_id = p.tenant_id AND mv.product_id = p.product_id`
)
