// Package query разбирает HTTP-фильтры выдачи.
package query

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// ParseOfferFacetSelection разбирает перечень запрошенных фасетов.
func ParseOfferFacetSelection(values url.Values, query *ports.OfferQuery) error {
	raw, present := values["facets"]
	legacyEmpty := present && len(raw) == 1 && raw[0] == ""
	explicitNone := present && len(raw) == 1 && raw[0] == "none"
	if present {
		codes, err := parseFacetCodes(raw)
		if err != nil {
			return err
		}
		query.Facets = &codes
	}
	if raw, present := values["attributeFacets"]; present {
		if len(raw) != 1 || raw[0] != "true" && raw[0] != "false" {
			return appcatalog.ErrInvalidQuery.WithMessage("attributeFacets — true или false")
		}
		enabled := raw[0] == "true"
		if explicitNone && enabled || !legacyEmpty && !enabled && query.Facets != nil &&
			slices.Contains(*query.Facets, ports.FacetAttributes) {
			return appcatalog.ErrInvalidQuery.WithMessage("facets и attributeFacets противоречат друг другу")
		}
		// Старый флаг переводится здесь: приложение использует только единый список.
		switch {
		case query.Facets == nil && !enabled:
			codes := []ports.FacetCode{ports.FacetCategory, ports.FacetTenant, ports.FacetInStock, ports.FacetPrice}
			query.Facets = &codes
		case legacyEmpty && !enabled:
			codes := []ports.FacetCode{}
			query.Facets = &codes
		case query.Facets != nil && enabled && !slices.Contains(*query.Facets, ports.FacetAttributes):
			codes := append(*query.Facets, ports.FacetAttributes)
			query.Facets = &codes
		}
	}
	return nil
}

func parseFacetCodes(raw []string) ([]ports.FacetCode, error) {
	if len(raw) == 1 && raw[0] == "none" {
		return []ports.FacetCode{}, nil
	}
	if len(raw) == 1 && raw[0] == "" {
		// Пустой селектор PR44 уже опубликован как «только атрибуты».
		return []ports.FacetCode{ports.FacetAttributes}, nil
	}
	codes := []ports.FacetCode{}
	seen := map[ports.FacetCode]bool{}
	for _, list := range raw {
		for _, value := range strings.Split(list, ",") {
			code := ports.FacetCode(value)
			if !code.Valid() || seen[code] {
				return nil, appcatalog.ErrInvalidQuery.WithMessage("неизвестный или повторный фасет; none — отдельно")
			}
			codes = append(codes, code)
			seen[code] = true
		}
	}
	return codes, nil
}

// ParseCatalogOfferQuery добавляет exact только каталогу: общий разбор используется также рекламой.
func ParseCatalogOfferQuery(r *http.Request) (ports.OfferQuery, error) {
	query, err := ParseOfferQuery(r)
	if err != nil {
		return query, err
	}

	if exact, present := r.URL.Query()["exact"]; present {
		if len(exact) != 1 || (exact[0] != "true" && exact[0] != "false") {
			return query, appcatalog.ErrInvalidQuery.WithMessage("exact — true или false")
		}
		query.Exact = exact[0] == "true"
	}

	if item, supplied := r.URL.Query()["itemId"]; supplied {
		if len(item) != 1 {
			return query, appcatalog.ErrInvalidQuery
		}
		if _, err := taxonomy.ParseItemID(item[0]); err != nil {
			return query, appcatalog.ErrInvalidQuery
		}
		query.ItemID = item[0]
	}
	query.FacetKeys = r.URL.Query()["facetKeys"]
	if histogram, present := r.URL.Query()["priceHistogram"]; present {
		if len(histogram) != 1 || (histogram[0] != "true" && histogram[0] != "false") {
			return query, appcatalog.ErrInvalidQuery.WithMessage("priceHistogram — true или false")
		}
		query.PriceHistogram = histogram[0] == "true"
	}

	return query, nil
}

// ParseOfferQuery разбирает фильтры каталога из HTTP-запроса.
func ParseOfferQuery(r *http.Request) (ports.OfferQuery, error) {
	text, err := appcatalog.NormalizeQueryText(r.URL.Query().Get("q"))
	if err != nil {
		return ports.OfferQuery{}, err
	}
	if err := ValidateDeliveryContext(r); err != nil {
		return ports.OfferQuery{}, err
	}
	values := r.URL.Query()
	query := ports.OfferQuery{
		Text:       text,
		TenantIDs:  values["tenant"],
		GroupID:    values.Get("groupId"),
		CategoryID: values.Get("category"),
		Sort:       ports.OfferSort(values.Get("sort")),
	}
	for _, key := range []string{"category", "categoryId"} {
		if len(values[key]) > 1 {
			return query, appcatalog.ErrInvalidQuery.WithMessage("категория должна быть указана один раз")
		}
	}
	if alias, present := values["categoryId"]; present {
		if _, canonical := values["category"]; canonical && query.CategoryID != alias[0] {
			return query, appcatalog.ErrInvalidQuery.WithMessage("category и categoryId противоречат друг другу")
		}
		query.CategoryID = alias[0]
	}
	if err := ParseOfferFacetSelection(values, &query); err != nil {
		return query, err
	}

	if tracks, present := values["track"]; present {
		if len(tracks) != 1 || (tracks[0] != "true" && tracks[0] != "1") {
			return query, appcatalog.ErrInvalidQuery.WithMessage("track — true или 1")
		}
		query.TrackQuery = true
	}

	query.Attributes, err = parseOfferAttributes(values)
	if err != nil {
		return query, err
	}

	if query.Limit, err = httpkit.IntParam(values.Get("limit")); err != nil {
		return query, appcatalog.ErrInvalidQuery.WithMessage("limit — целое число")
	}
	if query.Offset, err = httpkit.IntParam(values.Get("offset")); err != nil {
		return query, appcatalog.ErrInvalidQuery.WithMessage("offset — целое число")
	}
	if query.PriceMin, err = rublesParam(values.Get("priceMin")); err != nil {
		return query, appcatalog.ErrInvalidQuery.WithMessage("priceMin — рубли, не больше двух знаков после точки")
	}
	if query.PriceMax, err = rublesParam(values.Get("priceMax")); err != nil {
		return query, appcatalog.ErrInvalidQuery.WithMessage("priceMax — рубли, не больше двух знаков после точки")
	}

	if raw := values.Get("inStock"); raw != "" {
		query.InStockSet = true
		if query.InStock, err = strconv.ParseBool(raw); err != nil {
			return query, appcatalog.ErrInvalidQuery.WithMessage("inStock — true или false")
		}
	}

	return query, nil
}

func rublesParam(raw string) (*int64, error) {
	if raw == "" {
		return nil, nil
	}

	amount, err := httpkit.ParseRubles(raw)
	if err != nil {
		return nil, err
	}

	value := amount.Kopecks()
	return &value, nil
}

// annotateDelivery оставляет предложение видимым, но явно запрещает доставку вне зон продавца.
func parseOfferAttributes(values url.Values) (map[string]ports.AttributeFilter, error) {
	filters := map[string]ports.AttributeFilter{}
	for key, values := range values {
		if !strings.HasPrefix(key, "attr.") {
			continue
		}
		code := strings.TrimPrefix(key, "attr.")
		var bound string
		if strings.HasSuffix(code, ".min") {
			code = strings.TrimSuffix(code, ".min")
			bound = "min"
		} else if strings.HasSuffix(code, ".max") {
			code = strings.TrimSuffix(code, ".max")
			bound = "max"
		}
		filter := filters[code]
		if bound != "" {
			if len(values) != 1 || values[0] == "" {
				return nil, appcatalog.ErrInvalidQuery
			}
			if bound == "min" {
				filter.Min = values[0]
			} else {
				filter.Max = values[0]
			}
		} else {
			filter.Values = values
		}
		filters[code] = filter
	}
	return filters, nil
}

// ValidateDeliveryContext проверяет признаки доставки в HTTP-запросе.
func ValidateDeliveryContext(r *http.Request) error {
	carrier, region := r.URL.Query().Get("deliveryCarrier"), r.URL.Query().Get("deliveryRegion")
	if (carrier == "") != (region == "") || len(carrier) > 64 || len(region) > 128 {
		return httpkit.ErrInvalidQuery.WithMessage("deliveryCarrier и deliveryRegion передаются вместе")
	}
	return nil
}
