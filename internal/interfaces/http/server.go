// Package http собирает маршруты и общую цепочку обработки HTTP.
package http

import (
	"log/slog"
	"net/http"
	"slices"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/cart"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/health"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/messaging"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/moderationstatus"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/operator"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/order"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/participant"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/reference"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/returns"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/searchfeedback"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/synonyms"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/taxonomy"
)

// Deps объединяет зависимости HTTP-контекстов и настройки сервера.
type Deps struct {
	Budget             httpkit.Budget
	ServerAPIToken     string
	ReferenceReadToken string
	Logger             *slog.Logger
	Registerer         prometheus.Registerer
	Buyer              buyer.Dependencies
	Cart               cart.Dependencies
	Catalog            catalog.Dependencies
	CatalogItem        catalogitem.Dependencies
	Checkout           checkout.Dependencies
	Delivery           delivery.Dependencies
	Health             health.Dependencies
	Messaging          messaging.Dependencies
	Moderation         moderation.Dependencies
	ModerationStatus   moderationstatus.Dependencies
	MoneyRefund        moneyrefund.Dependencies
	Operator           operator.Dependencies
	Order              order.Dependencies
	Participant        participant.Dependencies
	Promotion          promotion.Dependencies
	Reference          reference.Dependencies
	Returns            returns.Dependencies
	SearchFeedback     searchfeedback.Dependencies
	Synonyms           synonyms.Dependencies
	Taxonomy           taxonomy.Dependencies
}

type middleware func(http.HandlerFunc) http.HandlerFunc

type guardDeps struct {
	buyer        *buyer.Handlers
	checkout     *checkout.Handlers
	operator     *operator.Handlers
	returns      *returns.Handlers
	machineToken string
	readerToken  string
}

// NewHandler регистрирует таблицы контекстов и оборачивает mux наблюдением запросов.
func NewHandler(deps Deps) http.Handler {
	if deps.Budget.RequestTimeout <= 0 || deps.Budget.ReferenceImportTimeout <= 0 {
		panic("сроки HTTP должны быть положительными")
	}
	routes, guards := assemble(deps)
	mux := http.NewServeMux()
	for _, route := range routes {
		register(mux, route, deps.Budget, guards[route.Protection])
	}
	return httpkit.Observe(deps.Logger, httpkit.NewMetrics(deps.Registerer), mux)
}

func register(mux *http.ServeMux, route httpkit.Route, budget httpkit.Budget, guard middleware) {
	handler := route.Handler
	if route.Method == "" {
		mux.HandleFunc(route.Path, handler)
		return
	}
	if guard != nil {
		handler = guard(handler)
	}
	handler = httpkit.RequestBudget(route.Class, budget, httpkit.MoneyContract(route.Path, route.Money, handler))
	mux.HandleFunc(route.Method+" "+route.Path, handler)
	for _, alias := range route.Aliases {
		mux.HandleFunc(route.Method+" "+alias, handler)
	}
}

func assemble(deps Deps) ([]httpkit.Route, map[httpkit.Protection]middleware) {
	buyers := buyer.New(deps.Buyer)
	orders := checkout.New(deps.Checkout)
	gateway := operator.New(deps.Operator)
	purchases := returns.New(deps.Returns)
	feedback := searchfeedback.New(deps.SearchFeedback)
	deps.Catalog.Search = feedback

	return slices.Concat(
			buyers.Routes(),
			cart.New(deps.Cart).Routes(),
			catalog.New(deps.Catalog).Routes(),
			catalogitem.New(deps.CatalogItem).Routes(),
			orders.Routes(),
			delivery.New(deps.Delivery).Routes(),
			health.New(deps.Health).Routes(),
			messaging.New(deps.Messaging).Routes(),
			moderation.New(deps.Moderation).Routes(),
			moderationstatus.New(deps.ModerationStatus).Routes(),
			moneyrefund.New(deps.MoneyRefund).Routes(),
			gateway.Routes(),
			order.New(deps.Order).Routes(),
			participant.New(deps.Participant).Routes(),
			promotion.New(deps.Promotion).Routes(),
			reference.New(deps.Reference, deps.Registerer).Routes(),
			purchases.Routes(),
			feedback.Routes(),
			synonyms.New(deps.Synonyms).Routes(),
			taxonomy.New(deps.Taxonomy).Routes(),
		), protections(guardDeps{
			buyer:        buyers,
			checkout:     orders,
			operator:     gateway,
			returns:      purchases,
			machineToken: deps.ServerAPIToken,
			readerToken:  deps.ReferenceReadToken,
		})
}

func protections(deps guardDeps) map[httpkit.Protection]middleware {
	return map[httpkit.Protection]middleware{
		httpkit.Buyer:         deps.buyer.Required,
		httpkit.PrivateBuyer:  chain(httpkit.Private, deps.buyer.Required),
		httpkit.OptionalBuyer: deps.buyer.PublicBuyer,
		httpkit.Machine: func(next http.HandlerFunc) http.HandlerFunc {
			return promotion.ServerAPI(deps.machineToken, next)
		},
		httpkit.Operator:              deps.operator.Only,
		httpkit.PurchaseBuyer:         deps.returns.Buyer,
		httpkit.PrivatePurchaseBuyer:  chain(httpkit.Private, deps.returns.Buyer),
		httpkit.AdmittedPurchaseBuyer: chain(httpkit.Private, deps.returns.AdmittedBuyer),
		httpkit.PrivateOperator:       chain(deps.operator.Only, httpkit.Private),
		httpkit.PrivateNamedOperator:  chain(deps.operator.Live, httpkit.Private),
		httpkit.PaymentBuyer:          chain(deps.checkout.PaymentBrowser, deps.buyer.Required),
		httpkit.ReferenceReader: func(next http.HandlerFunc) http.HandlerFunc {
			return reference.Reader(deps.readerToken, deps.operator.Only(next), next)
		},
		httpkit.ReferenceImport: chain(deps.operator.Only, reference.ImportBudget),
	}
}

func chain(outer, inner middleware) middleware {
	return func(next http.HandlerFunc) http.HandlerFunc { return outer(inner(next)) }
}
