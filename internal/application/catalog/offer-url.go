package catalog

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

const maxOfferURLLength = 200

// OfferByURL находит ключ по адресу и читает ту же карточку, что Offer.
func (q *Queries) OfferByURL(ctx context.Context, slug, url string) (ports.OfferDocument, error) {
	if strings.TrimSpace(url) == "" || utf8.RuneCountInString(url) > maxOfferURLLength || strings.ContainsRune(url, 0) {
		return ports.OfferDocument{}, ErrInvalidQuery.WithMessage("адрес товара должен содержать от 1 до 200 символов")
	}
	id, err := q.urls.ByURL(ctx, slug, url)
	if err != nil {
		return ports.OfferDocument{}, err
	}
	return q.Offer(ctx, id)
}
