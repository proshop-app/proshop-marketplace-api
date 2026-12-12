// Package httpkit содержит общие инструменты HTTP-транспорта.
package httpkit

import "net/http"

// Protection описывает порядок защит от внешней к внутренней.
type Protection string

// Цепочки допуска из таблиц маршрутов.
const (
	Buyer                 Protection = "buyer"
	PrivateBuyer          Protection = "private-cache+buyer"
	OptionalBuyer         Protection = "optional-buyer"
	Machine               Protection = "machine"
	Operator              Protection = "operator"
	PurchaseBuyer         Protection = "purchase-buyer"
	PrivatePurchaseBuyer  Protection = "private-cache+purchase-buyer"
	AdmittedPurchaseBuyer Protection = "private-cache+admitted-purchase-buyer"
	PrivateOperator       Protection = "operator+private-cache"
	PrivateNamedOperator  Protection = "named-operator+private-cache"
	PaymentBuyer          Protection = "payment-browser+buyer"
	ReferenceReader       Protection = "reference-reader-or-operator"
	ReferenceImport       Protection = "operator+reference-import-budget"
)

// Endpoint — запись таблицы контекста до привязки к экземпляру обработчиков.
type Endpoint[T any] struct {
	Method     string
	Path       string
	Class      RequestClass
	Protection Protection
	Handler    func(*T, http.ResponseWriter, *http.Request)
	Aliases    []string
	Money      RubleGuard
}

// Route — запись с привязанным обработчиком для общего mux.
type Route struct {
	Method     string
	Path       string
	Class      RequestClass
	Protection Protection
	Handler    http.HandlerFunc
	Aliases    []string
	Money      RubleGuard
}

// Bind привязывает таблицу к методам экземпляра обработчиков.
func Bind[T any](h *T, endpoints []Endpoint[T]) []Route {
	routes := make([]Route, 0, len(endpoints))
	for _, endpoint := range endpoints {
		routes = append(routes, Route{
			Method:     endpoint.Method,
			Path:       endpoint.Path,
			Class:      endpoint.Class,
			Protection: endpoint.Protection,
			Handler:    func(w http.ResponseWriter, r *http.Request) { endpoint.Handler(h, w, r) },
			Aliases:    endpoint.Aliases,
			Money:      endpoint.Money,
		})
	}
	return routes
}
