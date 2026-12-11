package catalog

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

const maxOfferURLLength = 200

// OfferByURL читает текущий адрес в индексе, при промахе разрешает прежний адрес.
func (q *Queries) OfferByURL(ctx context.Context, slug, url string) (ports.OfferDocument, error) {
	if strings.TrimSpace(url) == "" || utf8.RuneCountInString(url) > maxOfferURLLength || strings.ContainsRune(url, 0) {
		return ports.OfferDocument{}, ErrInvalidQuery.WithMessage("адрес товара должен содержать от 1 до 200 символов")
	}
	url = strings.ToLower(url)
	doc, found, err := q.index.GetByURL(ctx, slug, url)
	if err != nil {
		return ports.OfferDocument{}, err
	}
	if found {
		if !doc.Visible {
			return ports.OfferDocument{}, catalog.ErrOfferNotFound
		}
		return doc, nil
	}

	id, err := q.urls.ByURL(ctx, slug, url)
	if err != nil {
		return ports.OfferDocument{}, err
	}
	return q.Offer(ctx, id)
}
