package taxonomy

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

const (
	dictionaryBindingsPath   = "/api/v1/taxonomy/dictionary-bindings"
	dictionarySourcesPath    = "/api/v1/taxonomy/dictionary-sources"
	putDictionaryBindingPath = "/api/v1/operator/taxonomy/dictionary-bindings/{attributeCode}"
	categoriesPath           = "/api/v1/taxonomy/categories"
	schemaPath               = "/api/v1/taxonomy/categories/{id}/schema"
	versionPath              = "/api/v1/taxonomy/version"
	revalidationFailuresPath = "/api/v1/operator/taxonomy/revalidation-failures"
	currentPath              = "/api/v1/operator/taxonomy"
	loadPath                 = "/api/v1/operator/taxonomy/{part}"
	attributesPath           = "/api/v1/taxonomy/attributes"
	schemasPath              = "/api/v1/taxonomy/schemas"
	publicationPath          = "/api/v1/operator/catalog/offers/{offerId}/publication"
)

var endpoints = []httpkit.Endpoint[Handlers]{
	{
		Method:  http.MethodGet,
		Path:    dictionaryBindingsPath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).dictionaryBindings,
	},
	{
		Method:  http.MethodGet,
		Path:    dictionarySourcesPath,
		Class:   httpkit.ReadRequest,
		Handler: (*Handlers).dictionarySources,
	},
	{
		Method:     http.MethodPut,
		Path:       putDictionaryBindingPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).putDictionaryBinding,
	},
	{
		Method:     http.MethodDelete,
		Path:       putDictionaryBindingPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).deleteDictionaryBinding,
	},
	{Method: http.MethodGet, Path: categoriesPath, Class: httpkit.ReadRequest, Handler: (*Handlers).categories},
	{Method: http.MethodGet, Path: schemaPath, Class: httpkit.ReadRequest, Handler: (*Handlers).Schema},
	{Method: http.MethodGet, Path: versionPath, Class: httpkit.ReadRequest, Handler: (*Handlers).version},
	{
		Method:     http.MethodGet,
		Path:       revalidationFailuresPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).revalidationFailures,
	},
	{
		Method:     http.MethodGet,
		Path:       currentPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).current,
	},
	{
		Method:     http.MethodPut,
		Path:       loadPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).load,
	},
	{
		Method:     http.MethodGet,
		Path:       loadPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).download,
	},
	{Method: http.MethodGet, Path: attributesPath, Class: httpkit.ReadRequest, Handler: (*Handlers).attributes},
	{Method: http.MethodGet, Path: schemasPath, Class: httpkit.ReadRequest, Handler: (*Handlers).schemas},
	{
		Method:     http.MethodGet,
		Path:       publicationPath,
		Class:      httpkit.BackgroundRequest,
		Protection: httpkit.Operator,
		Handler:    (*Handlers).publication,
	},
}

// Routes привязывает обработчики к таблице маршрутов контекста.
func (h *Handlers) Routes() []httpkit.Route {
	return httpkit.Bind(h, endpoints)
}
