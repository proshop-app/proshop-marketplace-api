package http

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

// parseCatalogOfferQuery добавляет exact только каталогу: общий разбор используется также рекламой.
func parseCatalogOfferQuery(r *http.Request) (ports.OfferQuery, error) {
	query, err := parseOfferQuery(r)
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

func parseOfferQuery(r *http.Request) (ports.OfferQuery, error) {
	text, err := appcatalog.NormalizeQueryText(r.URL.Query().Get("q"))
	if err != nil {
		return ports.OfferQuery{}, err
	}
	if err := validateDeliveryContext(r); err != nil {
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
	if err := parseOfferFacetSelection(values, &query); err != nil {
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

	if query.Limit, err = intParam(values.Get("limit")); err != nil {
		return query, appcatalog.ErrInvalidQuery.WithMessage("limit — целое число")
	}
	if query.Offset, err = intParam(values.Get("offset")); err != nil {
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

func intParam(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}

	return strconv.Atoi(raw)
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
