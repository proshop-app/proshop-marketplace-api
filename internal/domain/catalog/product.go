// Package catalog — проекция каталогов магазинов и предложения маркетплейса.
// Проекция не источник истины: перед оплатой цена и наличие перепроверяются
// у магазина.
package catalog

import (
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Category — категория товара в каталоге магазина.
type Category struct {
	ID   string
	Name string
	URL  string
}

// Card — то, что покупатель видит о товаре.
type Card struct {
	TileKey     string
	VariantKey  string
	Variants    *Variants
	Marketplace *taxonomy.Card
	Publication taxonomy.Publication
	Name        string
	Description string
	Image       string
	Assets      []string
	URL         string
	SKU         string
	Categories  []Category
	VariantsID  string
	// Visible — товар включён в каталоге магазина.
	Visible bool
}

// Snapshot — снимок товара из события проекции: полная карточка или удаление
// с монотонной ревизией источника.
type Snapshot struct {
	// HasPrice отличает отсутствие публичного профиля от допустимой нулевой цены.
	HasPrice      bool
	TenantID      ids.TenantID
	ProductID     ids.ProductID
	Revision      int64
	SalesCount    int64
	StockRevision int64
	AverageRating float64
	RatingsCount  int64
	Deleted       bool
	Card          Card
	Price         money.Money
	BasePrice     money.Money
	Available     int
	// At — время публикации события; по нему снимок сравнивается с сигналами.
	At time.Time
}

// ProductState — плоский снимок записи проекции.
type ProductState struct {
	// HasPrice отличает отсутствие публичного профиля от допустимой нулевой цены.
	HasPrice      bool
	TenantID      ids.TenantID
	ProductID     ids.ProductID
	Revision      int64
	SalesCount    int64
	StockRevision int64
	AverageRating float64
	RatingsCount  int64
	Deleted       bool
	Card          Card
	Price         money.Money
	BasePrice     money.Money
	Available     int
	ProjectedAt   time.Time
	Version       int64
	UpdatedAt     time.Time
}

// Product — товар магазина в проекции маркетплейса.
type Product struct {
	state         ProductState
	originVersion int64
	originURL     string
}

// NewProduct заводит запись из первого снимка.
func NewProduct(snapshot Snapshot, now time.Time) (*Product, error) {
	if err := snapshot.validate(); err != nil {
		return nil, err
	}
	product := &Product{}
	product.assign(snapshot, now)

	return product, nil
}

// RestoreProduct поднимает запись из хранилища.
func RestoreProduct(state ProductState) *Product {
	state.Card.Assets = append([]string(nil), state.Card.Assets...)
	return &Product{
		state:         state,
		originVersion: state.Version,
		originURL:     state.Card.URL,
	}
}

// Apply применяет снимок с ревизией больше текущей; повтор и старые ревизии
// не меняют запись — так переигрывание топика безопасно.
func (p *Product) Apply(snapshot Snapshot, now time.Time) (bool, error) {
	if err := snapshot.validate(); err != nil {
		return false, err
	}
	if snapshot.TenantID != p.state.TenantID || snapshot.ProductID != p.state.ProductID {
		return false, ErrInvalidSnapshot.WithMessage("снимок другого товара")
	}
	if snapshot.Revision <= p.state.Revision {
		return false, nil
	}

	previous := p.state
	p.assign(snapshot, now)
	if SameValidationContent(previous, p.state) {
		p.state.Card.Publication = previous.Card.Publication
	}

	return true, nil
}

func (p *Product) assign(snapshot Snapshot, now time.Time) {
	available := snapshot.Available
	if available < 0 {
		available = 0
	}

	p.state.TenantID = snapshot.TenantID
	p.state.ProductID = snapshot.ProductID
	p.state.Revision = snapshot.Revision
	p.state.SalesCount = snapshot.SalesCount
	p.state.StockRevision = snapshot.StockRevision
	rating, _ := NormalizeRating(snapshot.AverageRating, snapshot.RatingsCount)
	p.state.AverageRating = rating.Value
	p.state.RatingsCount = snapshot.RatingsCount
	p.state.Deleted = snapshot.Deleted
	p.state.ProjectedAt = snapshot.At
	p.state.Version = p.originVersion + 1
	p.state.UpdatedAt = now

	if snapshot.Deleted {
		p.state.HasPrice = false
		p.state.Card = Card{}
		p.state.Price = money.Money{}
		p.state.BasePrice = money.Money{}
		p.state.Available = 0

		return
	}

	p.state.HasPrice = snapshot.HasPrice
	p.state.Card = snapshot.Card
	p.state.Card.Assets = append([]string(nil), snapshot.Card.Assets...)
	p.state.Card.Name = strings.TrimSpace(snapshot.Card.Name)
	p.state.Price = snapshot.Price
	p.state.BasePrice = snapshot.BasePrice
	p.state.Available = available
}

// State — снимок для хранения.
func (p *Product) State() ProductState { return p.state }

// OriginVersion — версия на момент чтения; у новой записи — ноль.
func (p *Product) OriginVersion() int64 { return p.originVersion }

// OriginURL — адрес на момент чтения.
func (p *Product) OriginURL() string { return p.originURL }

// MarkSaved фиксирует сохранённую версию и адрес.
func (p *Product) MarkSaved() {
	p.originVersion = p.state.Version
	p.originURL = p.state.Card.URL
}

// MarkSavedURL принимает адрес, выделенный хранилищем с учётом занятых адресов магазина.
func (p *Product) MarkSavedURL(url string) {
	p.state.Card.URL = url
	p.MarkSaved()
}

// Version — версия записи: растёт на каждое применённое изменение.
func (p *Product) Version() int64 { return p.state.Version }

func (s Snapshot) validate() error {
	if _, err := NormalizeRating(s.AverageRating, s.RatingsCount); err != nil {
		return err
	}
	switch {
	case s.Revision < 1:
		return ErrInvalidSnapshot.WithMessage("ревизия снимка должна быть больше нуля")
	case s.StockRevision < 0:
		return ErrInvalidSnapshot.WithMessage("отрицательная ревизия склада")
	case s.At.IsZero():
		return ErrInvalidSnapshot.WithMessage("у снимка нет времени")
	case s.Deleted:
		return nil
	case strings.TrimSpace(s.Card.Name) == "":
		return ErrInvalidSnapshot.WithMessage("у товара нет названия")
	case s.Price.IsNegative():
		return ErrInvalidSnapshot.WithMessage("отрицательная цена товара")
	case s.BasePrice.IsNegative():
		return ErrInvalidSnapshot.WithMessage("отрицательная базовая цена товара")
	default:
		return nil
	}
}
