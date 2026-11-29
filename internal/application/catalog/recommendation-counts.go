package catalog

import "context"

// Ранжирование возвращает предложения, а текущий состав продавцов читается один раз для всей подборки.
func (q *Queries) fillRecommendationCounts(ctx context.Context, cards []OfferCard) error {
	var ids []string
	seen := make(map[string]bool, len(cards))
	for _, card := range cards {
		id := card.Offer.ItemID
		if id != nil && !seen[*id] {
			seen[*id] = true
			ids = append(ids, *id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	counts, err := q.index.ItemCounts(ctx, ids)
	if err != nil {
		return err
	}
	for i, card := range cards {
		if id := card.Offer.ItemID; id != nil {
			if count, ok := counts[*id]; ok {
				cards[i].Offer.SellersCount = &count
			}
		}
	}
	return nil
}
