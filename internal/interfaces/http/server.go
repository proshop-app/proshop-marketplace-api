// Package http — REST маркетплейса: каталог для витрины, операторские ручки
// участников и служебные адреса. Обработчики тонкие: разбор запроса, вызов
// сценария приложения, ответ.
package http

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/prometheus/client_golang/prometheus"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	appcart "github.com/proshop-app/proshop-marketplace/internal/application/cart"
	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	appdelivery "github.com/proshop-app/proshop-marketplace/internal/application/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/application/messaging"
	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/application/moderationstatus"
	apprefund "github.com/proshop-app/proshop-marketplace/internal/application/moneyrefund"
	appoperator "github.com/proshop-app/proshop-marketplace/internal/application/operator"
	appparticipant "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/application/searchfeedback"
	appsynonyms "github.com/proshop-app/proshop-marketplace/internal/application/synonyms"
	apptaxonomy "github.com/proshop-app/proshop-marketplace/internal/application/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
)

// Check — проверка зависимости; Optional не закрывает готовность при частичном отказе.
type Check struct {
	Optional bool
	Name     string
	Probe    func(ctx context.Context) error
}

// Deps — сценарии и служебное, из которых собираются маршруты.
type Deps struct {
	MoneyRefunds           *apprefund.Service
	Items                  *catalogitem.Operator
	ItemContentCopy        *catalogitem.ContentCopy
	Cities                 *appbuyer.Cities
	RequestTimeout         time.Duration
	ReferenceImportTimeout time.Duration
	Statuses               *moderationstatus.Service
	Features               *appbuyer.Features
	Promotion              *apppromotion.Service
	ServerAPIToken         string
	Moderation             *appmoderation.Service
	Taxonomy               *apptaxonomy.Service
	Catalog                *appcatalog.Queries
	SearchFeedback         *searchfeedback.Feedback
	SearchBuyerKeys        *searchfeedback.BuyerKeys
	Participants           *appparticipant.Service
	Auth                   *appbuyer.Auth
	Carts                  *appcart.Service
	Directory              *appdelivery.Service
	Checkouts              *appcheckout.Service
	Returns                *appreturns.Service
	Reference              *appreference.Service
	CandidateIntake        *appreference.CandidateIntake
	Synonyms               *appsynonyms.Service
	OperatorToken          string
	// ReferenceReadToken — токен читателя реестра: снимок, resolve и чтение записей без прав оператора.
	ReferenceReadToken string
	OperatorUpdates    *appoperator.Updates
	OperatorAuth       *appoperator.Auth
	Dispatcher         *messaging.Dispatcher
	Events             *messaging.Events
	OperatorOrigin     string
	// TrustedProxies — сколько прокси перед сервисом дописывают X-Forwarded-For; 0 — заголовок не читается.
	TrustedProxies int
	Checks         []Check
	Metrics        http.Handler
	Registerer     prometheus.Registerer
	Logger         *slog.Logger
}

// route — маршрут: класс срока, метод, шаблон пути и обработчик.
type route struct {
	class   httpkit.RequestClass
	method  string
	path    string
	handler http.HandlerFunc
}

type routeGuard func(http.HandlerFunc) http.HandlerFunc

// routes собирает таблицу, которую тесты сверяют с api/openapi.yaml.
func routes(deps Deps) []route {
	machine := func(next http.HandlerFunc) http.HandlerFunc { return serverAPI(deps.ServerAPIToken, next) }
	gateway := &operatorHandlers{
		auth:           deps.OperatorAuth,
		updates:        deps.OperatorUpdates,
		events:         deps.Events,
		dispatcher:     deps.Dispatcher,
		origin:         deps.OperatorOrigin,
		trustedProxies: deps.TrustedProxies,
	}
	operator := func(next http.HandlerFunc) http.HandlerFunc { return gateway.only(deps.OperatorToken, next) }
	signedIn := func(next http.HandlerFunc) http.HandlerFunc { return buyerOnly(deps.Auth, next) }
	reader := func(next http.HandlerFunc) http.HandlerFunc {
		return referenceReader(deps.ReferenceReadToken, operator(next), next)
	}
	promotion := &promotionHandlers{
		service:        deps.Promotion,
		presentation:   deps.Catalog,
		trustedProxies: deps.TrustedProxies,
	}
	checkouts := &checkoutHandlers{checkouts: deps.Checkouts}

	result := buyerRoutes(deps, signedIn)
	result = append(result, participantRoutes(deps, machine, operator)...)
	result = append(result, participantModerationRoutes(deps, operator)...)
	result = append(result, promotionCampaignRoutes(promotion, operator)...)
	result = append(result, tenantCampaignRoutes(promotion, machine)...)
	result = append(result, promotionPlacementRoutes(promotion, machine, operator)...)
	result = append(result, moderationRoutes(deps, operator)...)
	result = append(result, operatorRoutes(gateway, operator)...)
	result = append(result, healthRoutes(deps)...)
	result = append(result, taxonomyRoutes(deps, operator)...)
	result = append(result, catalogRoutes(deps)...)
	result = append(result, operatorItemRoutes(deps, operator)...)
	result = append(result, cartRoutes(deps, signedIn)...)
	result = append(result, checkoutRoutes(deps, checkouts, signedIn, operator)...)
	result = append(result, returnRoutes(deps, operator)...)
	result = append(result, moneyRefundRoutes(deps, operator, gateway.live)...)
	result = append(result, paymentRoutes(checkouts, signedIn)...)
	result = append(result, referenceRoutes(deps, operator, reader, machine)...)
	return result
}

// NewHandler — маршруты маркетплейса.
func NewHandler(deps Deps) http.Handler {
	if deps.RequestTimeout <= 0 || deps.ReferenceImportTimeout <= 0 {
		panic("сроки HTTP должны быть положительными")
	}
	mux := http.NewServeMux()

	for _, r := range routes(deps) {
		handler := httpkit.RequestBudget(r.class, requestTimeouts(deps), moneyContract(r.path, r.handler))
		mux.HandleFunc(r.method+" "+r.path, handler)
		if r.path == shopOfferPath {
			mux.HandleFunc(r.method+" "+emptyShopOfferPath, handler)
			mux.HandleFunc(r.method+" "+emptyShopOfferPath+"/{$}", handler)
		}
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { writeError(w, r, httpkit.ErrRouteNotFound) })

	return httpkit.Observe(deps.Logger, httpkit.NewMetrics(deps.Registerer), mux)
}

func serverAPI(token string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if token == "" {
			http.NotFound(w, r)
			return
		}
		supplied, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(supplied)) != 1 {
			writeError(w, r, promotion.ErrUnauthorized)
			return
		}
		next(w, r)
	}
}

func requestTimeouts(deps Deps) httpkit.Budget {
	return httpkit.Budget{
		RequestTimeout:         deps.RequestTimeout,
		ReferenceImportTimeout: deps.ReferenceImportTimeout,
	}
}
