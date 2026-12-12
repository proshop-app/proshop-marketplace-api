package moderation

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func caseJSON(c moderation.CaseState) moderationCaseJSON {
	card := c.Card
	c.Card = nil
	if c.Reasons == nil {
		c.Reasons = []moderation.Reason{}
	}
	result := moderationCaseJSON{
		CaseState: c,
		OfferID:   ids.OfferID{Tenant: c.TenantID, Product: c.ProductID}.String(),
	}
	if card != nil {
		result.Offer = moderationOfferSummary{Name: card.Name, Image: card.Image, Price: httpkit.Rubles(card.Price)}
		result.Seller = card.Seller
	}
	return result
}

func verdictJSON(v *moderation.VerdictState) any {
	if v == nil {
		return nil
	}
	reasons := v.Reasons
	if reasons == nil {
		reasons = []moderation.Reason{}
	}
	var offer moderationOfferSummary
	var seller moderation.ReviewSeller
	if v.Card != nil {
		offer = moderationOfferSummary{Name: v.Card.Name, Image: v.Card.Image, Price: httpkit.Rubles(v.Card.Price)}
		seller = v.Card.Seller
	}
	return map[string]any{
		"offer":           offer,
		"seller":          seller,
		"operator":        v.Operator,
		"decision":        v.Decision,
		"rulesRevision":   v.RulesRevision,
		"taxonomyVersion": v.TaxonomyVersion,
		"offerId":         ids.OfferID{Tenant: v.TenantID, Product: v.ProductID}.String(),
		"tenantId":        v.TenantID,
		"productId":       v.ProductID,
		"revision":        v.Revision,
		"status":          v.Status,
		"reasons":         reasons,
		"decidedBy":       v.DecidedBy,
		"updatedAt":       v.UpdatedAt,
	}
}

func decisionJSON(d *moderation.Decision) any {
	if d == nil {
		return nil
	}
	return map[string]any{
		"id":       d.ID,
		"caseId":   d.CaseID,
		"operator": d.Operator,
		"action":   d.Action,
		"reason":   moderation.DecisionReason(d.Reason, d.ReasonMessage),
		"note":     d.Note,
		"revision": d.Revision,
		"at":       d.At,
	}
}

func moderationOfferResponse(card moderation.ReviewCard) moderationOfferJSON {
	return moderationOfferJSON{
		ReviewCard: card,
		Price:      httpkit.Rubles(card.Price),
		BasePrice:  httpkit.Rubles(card.BasePrice),
	}
}
