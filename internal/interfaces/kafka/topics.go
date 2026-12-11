// Package kafka — обработчики сообщений из топиков установки: разбор,
// определение магазина и вызов сценариев приложения.
package kafka

// Топики установки без префикса. Имена — как в сервере
// (src/common/enums/broker-topics.ts); события реестра платформы сервер
// заводит в своём PR-08d.
const (
	TopicProductProjected     = "catalog.product.projected"
	TopicProductProjectedBulk = "catalog.product.projected.bulk"
	TopicStockItemUpdated     = "stock.item.updated"
	TopicReturnChanged        = "orders.return.marketplace-changed"
	TopicUnclaimedReturned    = "orders.order.marketplace-unclaimed-returned"
	TopicOrderStatusChanged   = "orders.order.marketplace-status-changed"
	TopicTenantCreated        = "platform.tenant.created"
	TopicTenantUpdated        = "platform.tenant.updated"
	TopicTenantSuspended      = "platform.tenant.suspended"
	TopicTenantResumed        = "platform.tenant.resumed"
	TopicTenantDeleted        = "platform.tenant.deleted"
)

// HeaderTenant — заголовок с магазином, который ставит продюсер сервера.
const HeaderTenant = "x-tenant"

// tenantTopics — события реестра магазинов; все разбирает один обработчик.
var tenantTopics = []string{
	TopicTenantCreated,
	TopicTenantUpdated,
	TopicTenantSuspended,
	TopicTenantResumed,
	TopicTenantDeleted,
}

// SubscriptionTopics делит топики на основную подписку и массовую полосу,
// сохраняя один и тот же префикс установки. Статусы заказов читает своя полоса.
func SubscriptionTopics(prefix string, router *Router) (regular []string, bulk string) {
	prefix = prefixOf(prefix)
	for _, topic := range router.Topics() {
		if topic != TopicProductProjectedBulk && topic != TopicOrderStatusChanged && topic != TopicReturnChanged &&
			topic != TopicUnclaimedReturned {
			regular = append(regular, prefix+topic)
		}
	}
	return regular, prefix + TopicProductProjectedBulk
}

// OrderStatusTopic — топик статусов заказов с префиксом установки.
func OrderStatusTopic(prefix string) string { return prefixOf(prefix) + TopicOrderStatusChanged }

// ReturnTopic — топик снимков заявок с префиксом установки.
func ReturnTopic(prefix string) string { return prefixOf(prefix) + TopicReturnChanged }

// UnclaimedTopic возвращает имя топика невыкупа с префиксом установки.
func UnclaimedTopic(prefix string) string { return prefixOf(prefix) + TopicUnclaimedReturned }
