package http

import "net/http"

const (
	buyerReturnsPath   = "/api/v1/checkout/{checkoutId}/returns"
	buyerReturnPath    = buyerReturnsPath + "/{tenantId}/{returnId}"
	buyerUploadPath    = buyerReturnsPath + "/uploads/{tenantId}"
	returnDisputesPath = "/api/v1/operator/return-disputes"
	returnDisputePath  = returnDisputesPath + "/{tenantId}/{returnId}"
)

func returnRoutes(deps Deps, signedIn, operator routeGuard) []route {
	h := returnHandlers{service: deps.Returns}
	return []route{
		{writeRequest, http.MethodPost, buyerReturnsPath, signedIn(h.submit)},
		{readRequest, http.MethodGet, buyerReturnsPath, signedIn(h.list)},
		{readRequest, http.MethodGet, buyerReturnPath, signedIn(h.get)},
		{writeRequest, http.MethodPost, buyerUploadPath, signedIn(h.upload)},
		{readRequest, http.MethodGet, returnDisputesPath, operator(h.disputes)},
		{readRequest, http.MethodGet, returnDisputePath, operator(h.dispute)},
		{readRequest, http.MethodGet, returnDisputePath + "/photos", operator(h.photos)},
		{writeRequest, http.MethodPost, returnDisputePath + "/resolve", operator(h.resolve)},
	}
}
