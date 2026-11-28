package cart

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Totals содержит итог до скидки, после скидки и саму скидку.
type Totals struct {
	Total    money.Money
	Base     money.Money
	Discount money.Money
}

// LineView дополняет сохранённую строку суммами и продавцом.
type LineView struct {
	cart.Line
	Seller   *participant.Seller
	Amount   money.Money
	Base     money.Money
	Discount money.Money
	Percent  int
}

// GroupView сводит строки и промокод одного продавца.
type GroupView struct {
	TenantID  ids.TenantID
	PromoCode *cart.PromoCode
	Totals    Totals
}

// View содержит снимок корзины для ответа покупателю.
type View struct {
	ID             ids.UUID
	Lines          []LineView
	Groups         []GroupView
	Totals         Totals
	Version        int64
	ExpiresAt      time.Time
	SellerFailures map[ids.TenantID]error
}

// Snapshot представляет сохранённый снимок с согласованными суммами.
func Snapshot(state cart.State) (View, error) {
	restored := cart.Restore(state)
	total, err := restored.Total()
	if err != nil {
		return View{}, err
	}
	view := View{
		ID:        state.ID,
		Lines:     make([]LineView, 0, len(state.Lines)),
		Version:   state.Version,
		ExpiresAt: state.ExpiresAt,
		Totals:    Totals{Total: total},
	}
	for _, line := range state.Lines {
		item, err := cartLineView(line)
		if err != nil {
			return View{}, err
		}
		view.Totals.Base, err = view.Totals.Base.Add(item.Base)
		if err != nil {
			return View{}, err
		}
		view.Lines = append(view.Lines, item)
	}
	view.Totals.Discount, err = view.Totals.Base.Sub(total)
	if err != nil {
		return View{}, err
	}
	for _, group := range restored.Groups() {
		totals, err := cartGroupTotals(group.Lines)
		if err != nil {
			return View{}, err
		}
		view.Groups = append(view.Groups, GroupView{
			TenantID:  group.TenantID,
			PromoCode: group.PromoCode,
			Totals:    totals,
		})
	}
	return view, nil
}

func cartLineView(line cart.Line) (LineView, error) {
	amount, err := cart.LineAmount(line)
	if err != nil {
		return LineView{}, err
	}
	base, discount, percent, err := cart.PriceBreakdown(line.Price, line.Quantity, amount)
	if err != nil {
		return LineView{}, err
	}
	return LineView{
		Line:     line,
		Amount:   amount,
		Base:     base,
		Discount: discount,
		Percent:  percent,
	}, nil
}

func cartGroupTotals(lines []cart.Line) (Totals, error) {
	var totals Totals
	for _, line := range lines {
		item, err := cartLineView(line)
		if err != nil {
			return Totals{}, err
		}
		totals.Base, err = totals.Base.Add(item.Base)
		if err != nil {
			return Totals{}, err
		}
		totals.Total, err = totals.Total.Add(item.Amount)
		if err != nil {
			return Totals{}, err
		}
	}
	var err error
	totals.Discount, err = totals.Base.Sub(totals.Total)
	return totals, err
}

// PrepareCartView собирает продавцов для снимка корзины.
func (s *Service) PrepareCartView(ctx context.Context, state cart.State, err error) (View, error) {
	if err != nil {
		return View{}, err
	}
	view, err := Snapshot(state)
	if err != nil {
		return View{}, err
	}
	sellers, err := s.Sellers(ctx, state)
	if err != nil {
		return View{}, err
	}
	view.SellerFailures = sellers.Failures
	for i := range view.Lines {
		line := &view.Lines[i]
		tenant := line.Offer.Tenant
		line.Seller = sellers.Items[tenant]
		if sellers.Failures[tenant] != nil || (line.Seller != nil && line.Seller.UnavailableReason != "") {
			line.Issue = cart.IssueUnavailable
		}
	}
	return view, nil
}

// GetView читает корзину вместе с представлением продавцов.
func (s *Service) GetView(ctx context.Context, buyerID ids.UUID) (View, error) {
	state, err := s.Get(ctx, buyerID)
	return s.PrepareCartView(ctx, state, err)
}

// AddOnceView добавляет предложение с ключом повтора и возвращает снимок.
func (s *Service) AddOnceView(
	ctx context.Context,
	buyerID ids.UUID,
	offerID ids.OfferID,
	quantity int,
	key string,
) (View, error) {
	state, err := s.AddOnce(ctx, buyerID, offerID, quantity, key)
	return s.PrepareCartView(ctx, state, err)
}

// SetQuantityView изменяет количество и возвращает снимок.
func (s *Service) SetQuantityView(
	ctx context.Context,
	buyerID ids.UUID,
	offerID ids.OfferID,
	quantity int,
) (View, error) {
	state, err := s.SetQuantity(ctx, buyerID, offerID, quantity)
	return s.PrepareCartView(ctx, state, err)
}

// RemoveView снимает строку и возвращает снимок.
func (s *Service) RemoveView(ctx context.Context, buyerID ids.UUID, offerID ids.OfferID) (View, error) {
	state, err := s.Remove(ctx, buyerID, offerID)
	return s.PrepareCartView(ctx, state, err)
}

// VerifyView сверяет корзину с магазинами и возвращает снимок.
func (s *Service) VerifyView(ctx context.Context, buyerID ids.UUID) (View, error) {
	state, err := s.Verify(ctx, buyerID)
	return s.PrepareCartView(ctx, state, err)
}

// SetPromoView обновляет промокод и возвращает снимок.
func (s *Service) SetPromoView(
	ctx context.Context,
	buyerID ids.UUID,
	tenant ids.TenantID,
	code string,
) (View, error) {
	state, err := s.SetPromo(ctx, buyerID, tenant, code)
	return s.PrepareCartView(ctx, state, err)
}
