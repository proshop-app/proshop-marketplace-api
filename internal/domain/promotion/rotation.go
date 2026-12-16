package promotion

import (
	"sort"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Random позволяет тестировать ротацию без глобального генератора.
type Random interface{ IntN(int) int }

// Rotate равномерно выбирает одного кандидата для каждой позиции внешним генератором.
// Позиции одной страницы делят разные магазины, а один товар не показывается дважды.
func Rotate(candidates []CampaignState, random Random) []CampaignState {
	groups := map[int][]CampaignState{}
	positions := []int{}
	for _, candidate := range candidates {
		if candidate.Status != Active {
			continue
		}
		if len(groups[candidate.Position]) == 0 {
			positions = append(positions, candidate.Position)
		}
		groups[candidate.Position] = append(groups[candidate.Position], candidate)
	}
	sort.Ints(positions)
	result := []CampaignState{}
	for _, position := range positions {
		group := eligible(groups[position], result)
		if len(group) > 0 {
			result = append(result, group[random.IntN(len(group))])
		}
	}
	return result
}

// eligible оставляет магазины, которых на странице ещё нет. Единственный покупатель обеих
// позиций получает обе: оплаченное место не пустует, но товары на них разные.
func eligible(group, shown []CampaignState) []CampaignState {
	products := make(map[ids.OfferID]bool, len(shown))
	tenants := make(map[ids.TenantID]bool, len(shown))
	for _, campaign := range shown {
		products[campaign.Target.OfferID] = true
		tenants[campaign.TenantID] = true
	}
	others, rest := []CampaignState{}, []CampaignState{}
	for _, campaign := range group {
		switch {
		case products[campaign.Target.OfferID]:
		case tenants[campaign.TenantID]:
			rest = append(rest, campaign)
		default:
			others = append(others, campaign)
		}
	}
	if len(others) > 0 {
		return others
	}
	return rest
}
