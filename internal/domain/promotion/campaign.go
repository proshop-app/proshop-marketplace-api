// Package promotion содержит правила платного продвижения товаров.
package promotion

import (
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Kind перечисляет виды продвижения; вид определяет место.
type Kind string

// Status фиксирует жизненный цикл без возобновления остановленного размещения.
type Status string

// Action отделяет решение от статуса оплаты.
type Action string

// Значения контракта продвижения не зависят от конкретного магазина.
const (
	SponsoredSlot Kind   = "sponsored_slot"
	Banner        Kind   = "banner"
	Showcase      Kind   = "showcase"
	Draft         Status = "draft"
	Review        Status = "review"
	Approved      Status = "approved"
	Rejected      Status = "rejected"
	Active        Status = "active"
	Finished      Status = "finished"
	Stopped       Status = "stopped"
	Submit        Action = "submit"
	Approve       Action = "approve"
	Reject        Action = "reject"
	Finish        Action = "finish"
	Stop          Action = "stop"
	Revise        Action = "revise"
	Decline       Action = "decline"
	Activate      Action = "activate"
	ActorOperator        = "operator"
	ActorTenant          = "tenant"
	ActorSystem          = "system"
)

// Target сохраняет категорию площадки на момент заявки.
type Target struct {
	OfferID    ids.OfferID
	CategoryID string
	SaleID     string
	StoreID    string
	// ShopCategoryID — категория, с которой откроется страница магазина; пусто — вся витрина.
	ShopCategoryID string
}

// Marking хранит реквизиты рекламодателя и обязательный при одобрении erid.
type Marking struct {
	Advertiser string `json:"advertiser"`
	INN        string `json:"inn,omitempty"`
	ERID       string `json:"erid,omitempty"`
}

// CampaignState снимок размещения для сохранения и контроля конкурирующих изменений.
type CampaignState struct {
	ID              ids.UUID
	TenantID        ids.TenantID
	Kind            Kind
	PlacementCode   string
	Position        int
	Target          Target
	Creative        Creative
	Period          Period
	Price           money.Money
	Marking         Marking
	Payment         Payment
	Status          Status
	Version         int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
	Title           string
	RejectionReason string
}

// Campaign меняет размещение только через проверенные переходы.
type Campaign struct {
	state  CampaignState
	origin CampaignState
}

// Ruling — данные решения: примечание, метка рекламы, заморозка для отправки и возврат при остановке.
type Ruling struct {
	Note string
	ERID string
	Hold ids.UUID
	// RefundUnused возвращает магазину недели, которые не показывались.
	RefundUnused bool
}

// Decision неизменяемая запись журнала решений.
type Decision struct {
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Action Action    `json:"action"`
	Note   string    `json:"note,omitempty"`
}

// StoreTarget — реклама самого магазина: товара и категории у неё нет.
func StoreTarget(tenant ids.TenantID) Target { return Target{StoreID: string(tenant)} }

// NewCampaign создаёт черновик с новой версией и неоплаченным состоянием.
func NewCampaign(s CampaignState, now time.Time, location *time.Location) (*Campaign, error) {
	if _, err := ids.ParseUUID(string(s.ID)); err != nil {
		return nil, ErrInvalid
	}
	if err := validateInput(s, now, location); err != nil {
		return nil, err
	}
	s.Status = Draft
	s.Payment = Payment{Status: Pending}
	s.Version = 1
	s.CreatedAt = now
	s.UpdatedAt = now
	s.RejectionReason = ""
	return &Campaign{state: s}, nil
}

func validateInput(s CampaignState, now time.Time, location *time.Location) error {
	if s.Kind != KindOf(s.PlacementCode) {
		return ErrKindUnsupported
	}
	if s.TenantID == "" || s.Position < 1 || s.Price.Kopecks() <= 0 {
		return ErrInvalid
	}
	if err := validateTarget(s); err != nil {
		return err
	}
	if err := s.Creative.Validate(s.PlacementCode); err != nil {
		return err
	}
	if err := s.Marking.Validate(false); err != nil {
		return err
	}
	return s.Period.ValidateStart(now, location)
}

// validateTarget сверяет предмет рекламы с местом: в ряду и на баннере — сам магазин, в выдаче — его товар.
func validateTarget(s CampaignState) error {
	switch s.PlacementCode {
	case HomeStores:
		if s.Target != StoreTarget(s.TenantID) {
			return ErrInvalid
		}
		return nil
	case HomeTopBanner, HomeFeedBanner, CategoryBanner:
		return validateBannerTarget(s)
	case CategorySlot, SearchSlot:
		if s.Target.OfferID.Tenant != s.TenantID || s.Target.OfferID.Product == "" ||
			s.Target.SaleID != "" || s.Target.StoreID != "" || s.Target.ShopCategoryID != "" {
			return ErrInvalid
		}
		if s.Target.CategoryID == "" {
			return ErrOfferWithoutCategory
		}
		return nil
	default:
		return ErrInvalid
	}
}

// validateBannerTarget: баннер ведёт только на страницу своего магазина. Категория показа есть
// лишь у баннера категории.
func validateBannerTarget(s CampaignState) error {
	target := StoreTarget(s.TenantID)
	target.ShopCategoryID = s.Target.ShopCategoryID
	if s.PlacementCode == CategoryBanner {
		if s.Target.CategoryID == "" {
			return ErrBannerCategoryRequired
		}
		target.CategoryID = s.Target.CategoryID
	}
	if s.Target != target {
		return ErrInvalid
	}
	return nil
}

// RestoreCampaign восстанавливает исходный статус и версию для условного UPDATE.
func RestoreCampaign(s CampaignState) *Campaign { return &Campaign{state: s, origin: s} }

// State возвращает отделённый от агрегата снимок.
func (c *Campaign) State() CampaignState { return c.state }

// Origin сохраняет прочитанную версию для условного UPDATE.
func (c *Campaign) Origin() CampaignState { return c.origin }

// MarkSaved начинает новый цикл изменений после успешной записи.
func (c *Campaign) MarkSaved() { c.origin = c.state }

// Edit проверяет редактируемое состояние до изменения агрегата.
func (c *Campaign) Edit(input CampaignState, now time.Time, location *time.Location) (bool, error) {
	if c.state.Status != Draft && c.state.Status != Review && c.state.Status != Approved {
		return false, ErrConflict
	}
	if c.state.Status != Draft && (input.Period != c.state.Period ||
		input.Position != c.state.Position || input.PlacementCode != c.state.PlacementCode ||
		input.Creative != c.state.Creative) {
		return false, ErrConflict
	}
	if c.state.Status != Draft {
		input.Price = c.state.Price
	}
	if err := validateInput(input, now, location); err != nil {
		return false, err
	}
	if c.state.Status != Draft {
		if err := input.Marking.Validate(true); err != nil {
			return false, err
		}
	}
	if c.state.Status == Approved && strings.TrimSpace(input.Marking.ERID) == "" {
		return false, ErrERIDRequired
	}
	next := c.state
	next.Title = input.Title
	next.Kind = input.Kind
	next.PlacementCode = input.PlacementCode
	next.Position = input.Position
	next.Target = input.Target
	next.Creative = input.Creative
	next.Period = input.Period
	next.Price = input.Price
	next.Marking = input.Marking
	if next == c.state {
		return false, nil
	}
	c.state = next
	c.changed(now)
	return true, nil
}

// Tick не активирует неоплаченные кампании и не показывает уже истёкшие.
func (c *Campaign) Tick(now time.Time, location *time.Location) bool {
	before := c.state.Status
	day := now.In(location).Format(time.DateOnly)
	if c.state.Status == Approved && c.state.Payment.Status == Paid && day >= c.state.Period.From {
		c.state.Status = Active
	} else if c.state.Status != Active {
		return false
	}
	if day > c.state.Period.To {
		c.state.Status = Finished
	} else if c.state.Status == before {
		return false
	}
	c.changed(now)
	return true
}

func (c *Campaign) changed(now time.Time) {
	c.state.Version = c.origin.Version + 1
	if c.state.Version < 1 {
		c.state.Version = 1
	}
	c.state.UpdatedAt = now
}

// Occupies учитывает резерв заявки до завершения или остановки.
func Occupies(status Status) bool { return status == Review || status == Approved || status == Active }

// Validate допускает неполные реквизиты только в черновике.
func (m Marking) Validate(required bool) error {
	if required && (strings.TrimSpace(m.Advertiser) == "" || m.INN == "") {
		return ErrMarkingRequired
	}
	if m.INN == "" {
		return nil
	}
	if len(m.INN) != 10 && len(m.INN) != 12 {
		return ErrInvalid
	}
	for _, digit := range m.INN {
		if digit < '0' || digit > '9' {
			return ErrInvalid
		}
	}
	return nil
}
