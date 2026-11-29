package searchapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type itemAlternativeRequest struct {
	ProductID     ids.ProductID `json:"productId"`
	TenantID      ids.TenantID  `json:"tenantId"`
	ShopsLimit    int           `json:"shopsLimit"`
	OffersPerShop int           `json:"offersPerShop"`
}

type alternativePage struct {
	Offers    []offerDocument `json:"offers"`
	Total     int             `json:"total"`
	Truncated bool            `json:"truncated"`
}

// PutItemDocuments отправляет версии товаров в движок.
func (x *Index) PutItemDocuments(ctx context.Context, generation string, documents []ports.ItemDocument) error {
	path := "/item-documents"
	if generation != "" {
		path = "/generations/" + url.PathEscape(generation) + path
	}
	const envelopeBytes = len(`{"documents":[]}`)
	batch := make([]json.RawMessage, 0, min(batchLimit, len(documents)))
	size := envelopeBytes
	send := func() error {
		payload := struct {
			Documents []json.RawMessage `json:"documents"`
		}{batch}
		_, err := x.request(ctx, http.MethodPost, path, payload, nil)
		return err
	}
	for _, doc := range documents {
		raw, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		if len(raw)+envelopeBytes > requestLimit {
			return ErrInvalid.WithMessage("документ товара превышает размер пакета")
		}
		if len(batch) == batchLimit || size+len(raw)+1 > requestLimit {
			if err := send(); err != nil {
				return err
			}
			batch = batch[:0]
			size = envelopeBytes
		}
		batch = append(batch, raw)
		size += len(raw) + 1
	}
	if len(batch) == 0 {
		return nil
	}
	return send()
}

// SelectAlternatives получает предложения других магазинов по номеру товара.
func (x *Index) SelectAlternatives(ctx context.Context, id ids.OfferID) (ports.AlternativeSelection, error) {
	ctx, cancel := context.WithTimeout(ctx, buyerTimeout)
	defer cancel()
	q := itemAlternativeRequest{
		ProductID:     id.Product,
		TenantID:      id.Tenant,
		ShopsLimit:    ports.MaxAlternativeShops,
		OffersPerShop: ports.MaxOffersPerAlternativeShop,
	}
	var page alternativePage
	status, err := x.requestWith(
		ctx,
		http.MethodPost,
		"/items/alternatives",
		x.token,
		q,
		&page,
		bodyLimits{receive: 512 << 10},
		nil,
	)
	result := ports.AlternativeSelection{Total: page.Total, Truncated: page.Truncated}
	if status == http.StatusNotFound {
		return result, catalog.ErrOfferNotFound
	}
	if err != nil {
		return result, err
	}
	for _, doc := range page.Offers {
		offer, err := fromDocument(doc)
		if err != nil {
			return result, err
		}
		result.Offers = append(result.Offers, offer)
	}
	return result, nil
}

// ItemCounts читает сводки для уже отобранных предложений подборки.
func (x *Index) ItemCounts(ctx context.Context, ids []string) (map[string]int, error) {
	request := struct {
		IDs []string `json:"itemIds"`
	}{ids}
	var reply struct {
		Counts map[string]int `json:"counts"`
	}
	_, err := x.read(ctx, "/items/counts", request, &reply)
	if err == nil && reply.Counts == nil {
		return nil, ErrUnavailable.WithMessage("поиск не вернул счётчики товаров")
	}
	return reply.Counts, err
}
