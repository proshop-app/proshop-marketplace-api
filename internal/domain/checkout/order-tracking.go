package checkout

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// NewTracking принимает отслеживание магазина только с перевозчиком и безопасной ссылкой;
// пустой номер — отсутствие номера. Непригодное отслеживание — nil, статус заказа от него не зависит.
func NewTracking(carrier string, number *string, link string) *Tracking {
	if strings.TrimSpace(carrier) == "" || !ValidURL(link) {
		return nil
	}
	if number != nil && strings.TrimSpace(*number) == "" {
		number = nil
	}
	return &Tracking{Carrier: carrier, Number: number, URL: link}
}

// recordProgress сохраняет номер и путь заказа из состояния магазина. Время шага площадка не
// выдумывает: состояние без них прежний снимок не стирает.
func (g *Group) recordProgress(order SellerOrder) {
	number := strings.TrimSpace(order.Number)
	if number != "" && utf8.RuneCountInString(number) <= maxOrderNumber {
		g.OrderNumber = number
	}
	if steps := knownSteps(order.Steps); len(steps) > 0 {
		g.Steps = steps
	}
	if request := knownReturnRequest(order.ReturnRequest); request != nil {
		g.ReturnRequest = request
	}
}

// knownSteps оставляет шаги из словаря договора с настоящим временем.
func knownSteps(values []OrderStep) []OrderStep {
	var steps []OrderStep
	for _, step := range values {
		if len(steps) == maxOrderSteps {
			break
		}
		if ShopOrderStatus(step.Status) && !step.At.IsZero() {
			steps = append(steps, OrderStep{Status: step.Status, At: step.At.UTC()})
		}
	}
	return steps
}

// ValidURL допускает абсолютные ссылки HTTP(S) без учётных данных.
func ValidURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil
}
