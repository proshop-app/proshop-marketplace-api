package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type promotionOperatorInput struct {
	Title         string                `json:"title"`
	TenantID      ids.TenantID          `json:"tenantId"`
	Kind          promotion.Kind        `json:"kind"`
	PlacementCode string                `json:"placementCode"`
	Position      int                   `json:"position"`
	Target        promotionTargetJSON   `json:"target"`
	Period        promotion.Period      `json:"period"`
	Marking       promotionMarkingInput `json:"marking"`
}

type promotionTenantInput struct {
	Title         string                `json:"title"`
	PlacementCode string                `json:"placementCode"`
	Position      int                   `json:"position"`
	OfferID       string                `json:"offerId"`
	From          string                `json:"from"`
	Weeks         int                   `json:"weeks"`
	Marking       promotionMarkingInput `json:"marking"`
}

type promotionMarkingInput struct {
	promotion.Marking
	eridSupplied bool
}

func decodePromotion(raw []byte, p apppromotion.CampaignInput, tenant bool) (apppromotion.CampaignInput, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if tenant {
		body := promotionTenantInput{
			Title:         p.Title,
			PlacementCode: p.PlacementCode,
			Position:      p.Position,
			OfferID:       p.OfferID,
			From:          p.From,
			Weeks:         p.Weeks,
			Marking:       promotionMarkingInput{Marking: p.Marking},
		}
		if err := decodeCampaignObject(decoder, &body); err != nil {
			return p, err
		}
		p.Title, p.PlacementCode, p.Position = body.Title, body.PlacementCode, body.Position
		p.OfferID, p.From, p.Weeks = body.OfferID, body.From, body.Weeks
		p.Marking, p.ERIDSupplied = body.Marking.Marking, body.Marking.eridSupplied
		return p, nil
	}
	body := promotionOperatorInput{
		Title:         p.Title,
		TenantID:      p.TenantID,
		Kind:          p.Kind,
		PlacementCode: p.PlacementCode,
		Position:      p.Position,
		Target: promotionTargetJSON{
			OfferID:    p.OfferID,
			CategoryID: p.CategoryID,
			SaleID:     p.SaleID,
			StoreID:    p.StoreID,
		},
		Period:  p.Period,
		Marking: promotionMarkingInput{Marking: p.Marking},
	}
	if err := decodeCampaignObject(decoder, &body); err != nil {
		return p, err
	}
	p.Title, p.TenantID, p.Kind = body.Title, body.TenantID, body.Kind
	p.PlacementCode, p.Position = body.PlacementCode, body.Position
	p.OfferID, p.CategoryID = body.Target.OfferID, body.Target.CategoryID
	p.SaleID, p.StoreID = body.Target.SaleID, body.Target.StoreID
	p.Period, p.Marking, p.ERIDSupplied = body.Period, body.Marking.Marking, body.Marking.eridSupplied
	return p, nil
}

func decodeCampaignObject(decoder *json.Decoder, body any) error {
	if err := decoder.Decode(body); err != nil {
		return promotion.ErrInvalid.Wrap(err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		if err != nil {
			return promotion.ErrInvalid.Wrap(err)
		}
		return promotion.ErrInvalid
	}
	return nil
}

// UnmarshalJSON запоминает точное имя erid, сохраняя регистронезависимый разбор значений.
func (m *promotionMarkingInput) UnmarshalJSON(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil {
		return err
	}
	if start == nil {
		m.eridSupplied = false
		return nil
	}
	if start != json.Delim('{') {
		return promotion.ErrInvalid
	}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		key, ok := token.(string)
		if !ok {
			return promotion.ErrInvalid
		}
		var field *string
		switch {
		case strings.EqualFold(key, "advertiser"):
			field = &m.Advertiser
		case strings.EqualFold(key, "inn"):
			field = &m.INN
		case strings.EqualFold(key, "erid"):
			field = &m.ERID
			m.eridSupplied = m.eridSupplied || key == "erid"
		default:
			return promotion.ErrInvalid.WithMessage("неизвестное поле маркировки: " + key)
		}
		if err := decoder.Decode(field); err != nil {
			return err
		}
	}
	_, err = decoder.Token()
	return err
}
