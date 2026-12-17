package postgres

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// storedCampaignState фиксирует формат jsonb независимо от домена.
type storedCampaignState struct {
	ID              ids.UUID         `json:"ID"`
	TenantID        ids.TenantID     `json:"TenantID"`
	Kind            promotion.Kind   `json:"Kind"`
	PlacementCode   string           `json:"PlacementCode"`
	Position        int              `json:"Position"`
	Target          storedTarget     `json:"Target"`
	Creative        storedCreative   `json:"Creative"`
	Period          storedPeriod     `json:"Period"`
	Price           money.Money      `json:"Price"`
	Marking         storedMarking    `json:"Marking"`
	Payment         storedPayment    `json:"Payment"`
	Status          promotion.Status `json:"Status"`
	Version         int64            `json:"Version"`
	CreatedAt       time.Time        `json:"CreatedAt"`
	UpdatedAt       time.Time        `json:"UpdatedAt"`
	Title           string           `json:"Title"`
	RejectionReason string           `json:"RejectionReason"`
}

// storedTarget фиксирует формат jsonb независимо от домена.
type storedTarget struct {
	OfferID        storedOfferID `json:"OfferID"`
	CategoryID     string        `json:"CategoryID"`
	SaleID         string        `json:"SaleID"`
	StoreID        string        `json:"StoreID"`
	ShopCategoryID string        `json:"ShopCategoryID,omitempty"`
}

// storedCreative фиксирует формат jsonb независимо от домена.
type storedCreative struct {
	Desktop string `json:"desktop,omitempty"`
	Phone   string `json:"phone,omitempty"`
}

// storedPayment фиксирует формат jsonb независимо от домена.
type storedPayment struct {
	Status promotion.PaymentStatus `json:"Status"`
	Hold   ids.UUID                `json:"Hold"`
	Amount money.Money             `json:"Amount"`
	PaidOn string                  `json:"PaidOn"`
	// Прежнее поле refund хранило запись ручного возврата другого вида.
	Refunded money.Money `json:"Refunded"`
}

// storedMarking фиксирует формат jsonb независимо от домена.
type storedMarking struct {
	Advertiser string `json:"advertiser"`
	INN        string `json:"inn,omitempty"`
	ERID       string `json:"erid,omitempty"`
}

type storedOfferID struct {
	Tenant  ids.TenantID  `json:"Tenant"`
	Product ids.ProductID `json:"Product"`
}

type storedPeriod struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func storageState(s promotion.CampaignState) storedCampaignState {
	return storedCampaignState{
		ID:            s.ID,
		TenantID:      s.TenantID,
		Kind:          s.Kind,
		PlacementCode: s.PlacementCode,
		Position:      s.Position,
		Target:        storageTarget(s.Target),
		Creative:      storedCreative(s.Creative),
		Period: storedPeriod{
			From: s.Period.From,
			To:   s.Period.To,
		},
		Price: s.Price,
		Marking: storedMarking{
			Advertiser: s.Marking.Advertiser,
			INN:        s.Marking.INN,
			ERID:       s.Marking.ERID,
		},
		Payment: storedPayment{
			Status:   s.Payment.Status,
			Hold:     s.Payment.Hold,
			Amount:   s.Payment.Amount,
			PaidOn:   s.Payment.PaidOn,
			Refunded: s.Payment.Refund,
		},
		Status:          s.Status,
		Version:         s.Version,
		CreatedAt:       s.CreatedAt,
		UpdatedAt:       s.UpdatedAt,
		Title:           s.Title,
		RejectionReason: s.RejectionReason,
	}
}

func domainState(s storedCampaignState) promotion.CampaignState {
	return promotion.CampaignState{
		ID:            s.ID,
		TenantID:      s.TenantID,
		Kind:          s.Kind,
		PlacementCode: s.PlacementCode,
		Position:      s.Position,
		Target:        domainTarget(s.Target),
		Creative:      promotion.Creative(s.Creative),
		Period: promotion.Period{
			From: s.Period.From,
			To:   s.Period.To,
		},
		Price: s.Price,
		Marking: promotion.Marking{
			Advertiser: s.Marking.Advertiser,
			INN:        s.Marking.INN,
			ERID:       s.Marking.ERID,
		},
		Payment: promotion.Payment{
			Status: s.Payment.Status,
			Hold:   s.Payment.Hold,
			Amount: s.Payment.Amount,
			PaidOn: s.Payment.PaidOn,
			Refund: s.Payment.Refunded,
		},
		Status:          s.Status,
		Version:         s.Version,
		CreatedAt:       s.CreatedAt,
		UpdatedAt:       s.UpdatedAt,
		Title:           s.Title,
		RejectionReason: s.RejectionReason,
	}
}

func storageTarget(t promotion.Target) storedTarget {
	return storedTarget{
		OfferID:        storedOfferID{Tenant: t.OfferID.Tenant, Product: t.OfferID.Product},
		CategoryID:     t.CategoryID,
		SaleID:         t.SaleID,
		StoreID:        t.StoreID,
		ShopCategoryID: t.ShopCategoryID,
	}
}

func domainTarget(t storedTarget) promotion.Target {
	return promotion.Target{
		OfferID:        ids.OfferID{Tenant: t.OfferID.Tenant, Product: t.OfferID.Product},
		CategoryID:     t.CategoryID,
		SaleID:         t.SaleID,
		StoreID:        t.StoreID,
		ShopCategoryID: t.ShopCategoryID,
	}
}
