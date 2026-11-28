package checkout

import (
	"context"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// LineView содержит суммы строки по согласованной цене.
type LineView struct {
	checkout.Line
	Amount   money.Money
	Base     money.Money
	Discount money.Money
	Percent  int
}

// GroupView содержит продавца и рассчитанные суммы группы.
type GroupView struct {
	checkout.Group
	Seller    *participant.Seller
	LineViews []LineView
	Base      money.Money
	Discount  money.Money
	Total     money.Money
}

// View объединяет снимок покупки с рассчитанными суммами.
type View struct {
	checkout.State
	GroupViews           []GroupView
	Recipient            *checkout.Contact
	ConfirmationRequired bool
	CreationComplete     bool
	Payable              money.Money
	Paid                 money.Money
	Base                 money.Money
	Discount             money.Money
}

// ViewResult передаёт снимок и диагностику, в том числе при отказе с состоянием.
type ViewResult struct {
	View           *View
	Diagnostics    ReadDiagnostics
	SellerFailures map[ids.TenantID]error
}

// Snapshot считает суммы, не обращаясь к системам хранения.
func Snapshot(state checkout.State) (View, error) {
	payable, err := PaymentAmount(state)
	if err != nil &&
		!errors.Is(err, checkout.ErrTransition) &&
		!errors.Is(err, checkout.ErrPaymentPaused) &&
		!errors.Is(err, checkout.ErrPaymentExpired) && !errors.Is(err, checkout.ErrDeliveryChanged) {
		return View{}, err
	}

	purchase := checkout.Restore(state)
	view := View{
		State:                state,
		GroupViews:           make([]GroupView, 0, len(state.Groups)),
		ConfirmationRequired: purchase.NeedsConfirmation(),
		CreationComplete:     purchase.CreationComplete(),
		Payable:              payable,
	}

	for _, group := range state.Groups {
		item, err := GroupSnapshot(group)
		if err != nil {
			return View{}, err
		}
		if group.Paid() {
			view.Paid, err = view.Paid.Add(item.Total)
			if err != nil {
				return View{}, err
			}
		}
		if !group.Excluded() {
			view.Base, err = view.Base.Add(item.Base)
			if err != nil {
				return View{}, err
			}
		}
		view.GroupViews = append(view.GroupViews, item)
	}

	view.Discount, err = view.Base.Sub(state.GoodsTotal)
	if err != nil {
		return View{}, err
	}
	if view.Discount.IsNegative() {
		return View{}, money.ErrInvalid
	}
	return view, nil
}

// GroupSnapshot считает суммы по зафиксированным ценам группы.
func GroupSnapshot(group checkout.Group) (GroupView, error) {
	view := GroupView{Group: group}
	for _, line := range group.Lines {
		amount, err := cart.DiscountedAmount(line.Price, line.Quantity, line.Discounts)
		if err != nil {
			return GroupView{}, err
		}
		base, discount, percent, err := cart.PriceBreakdown(line.Price, line.Quantity, amount)
		if err != nil {
			return GroupView{}, err
		}
		view.Base, err = view.Base.Add(base)
		if err != nil {
			return GroupView{}, err
		}
		view.LineViews = append(view.LineViews, LineView{
			Line:     line,
			Amount:   amount,
			Base:     base,
			Discount: discount,
			Percent:  percent,
		})
	}
	var err error
	view.Discount, err = view.Base.Sub(group.Goods)
	if err != nil {
		return GroupView{}, err
	}
	if view.Discount.IsNegative() {
		return GroupView{}, money.ErrInvalid
	}
	view.Total, err = group.Goods.Add(group.DeliveryPrice)
	return view, err
}

// PrepareCheckoutView сохраняет снимок в тех отказах, где его должен получить покупатель.
func (s *Service) PrepareCheckoutView(
	ctx context.Context,
	buyerID ids.UUID,
	state checkout.State,
	cause error,
) (ViewResult, error) {
	if cause != nil && state.ID == "" && !errors.Is(cause, checkout.ErrDeliveryChanged) &&
		!errors.Is(cause, checkout.ErrPaymentPaused) {
		return ViewResult{}, cause
	}

	diagnostics := s.ReadDiagnostics()
	view, err := Snapshot(state)
	if err != nil {
		return ViewResult{}, diagnostics.UnreadableResponse(ctx, state, err)
	}
	sellers, err := s.Sellers(ctx, []checkout.State{state})
	if err != nil {
		return ViewResult{}, err
	}
	view.setSellers(sellers.Items)
	// Получателя видит только покупатель, которому принадлежит покупка.
	if state.Contact.Phone != "" && buyerID == state.BuyerID {
		view.Recipient = &state.Contact
	}
	return ViewResult{View: &view, Diagnostics: diagnostics, SellerFailures: sellers.Failures}, cause
}

func (v *View) setSellers(sellers map[ids.TenantID]*participant.Seller) {
	for i := range v.GroupViews {
		group := &v.GroupViews[i]
		group.Seller = sellers[group.TenantID]
	}
}

// CreateView создаёт покупку из корзины и собирает ответ.
func (s *Service) CreateView(ctx context.Context, buyerID ids.UUID, rawKey string) (ViewResult, error) {
	state, err := s.Create(ctx, buyerID, rawKey)
	return s.PrepareCheckoutView(ctx, buyerID, state, err)
}

// GetView читает покупку владельца с продавцами и рассчитанными суммами.
func (s *Service) GetView(ctx context.Context, buyerID ids.UUID, id ids.UUID) (ViewResult, error) {
	state, err := s.Get(ctx, buyerID, id)
	return s.PrepareCheckoutView(ctx, buyerID, state, err)
}

// QuoteView выбирает пункт выдачи и возвращает снимок с расчётом доставки.
func (s *Service) QuoteView(
	ctx context.Context,
	buyerID ids.UUID,
	id ids.UUID,
	carrier delivery.Carrier,
	pickupPointCode string,
	city string,
) (ViewResult, error) {
	state, err := s.Quote(ctx, buyerID, id, carrier, pickupPointCode, city)
	return s.PrepareCheckoutView(ctx, buyerID, state, err)
}

// ConfirmView подтверждает покупку и возвращает согласованный снимок.
func (s *Service) ConfirmView(ctx context.Context, buyerID ids.UUID, id ids.UUID) (ViewResult, error) {
	state, err := s.Confirm(ctx, buyerID, id)
	return s.PrepareCheckoutView(ctx, buyerID, state, err)
}

// CreateOrdersView готовит заказы продавцов и возвращает снимок покупки.
func (s *Service) CreateOrdersView(
	ctx context.Context,
	buyerID ids.UUID,
	id ids.UUID,
	contact checkout.Contact,
) (ViewResult, error) {
	state, err := s.CreateOrders(ctx, buyerID, id, contact)
	return s.PrepareCheckoutView(ctx, buyerID, state, err)
}

// CancelView отменяет покупку и возвращает итог операции.
func (s *Service) CancelView(ctx context.Context, buyerID ids.UUID, id ids.UUID) (ViewResult, error) {
	state, err := s.Cancel(ctx, buyerID, id)
	return s.PrepareCheckoutView(ctx, buyerID, state, err)
}

// RemoveGroupView снимает группу магазина и возвращает итог операции.
func (s *Service) RemoveGroupView(
	ctx context.Context,
	buyerID ids.UUID,
	id ids.UUID,
	tenant ids.TenantID,
) (ViewResult, error) {
	state, err := s.RemoveGroup(ctx, buyerID, id, tenant)
	return s.PrepareCheckoutView(ctx, buyerID, state, err)
}

// CancelPaidOrderView отменяет оплаченный заказ магазина и возвращает снимок покупки.
func (s *Service) CancelPaidOrderView(
	ctx context.Context,
	buyerID ids.UUID,
	id ids.UUID,
	tenant ids.TenantID,
) (ViewResult, error) {
	state, err := s.CancelPaidOrder(ctx, buyerID, id, tenant)
	return s.PrepareCheckoutView(ctx, buyerID, state, err)
}

// RequestReturnView запрашивает возврат заказа магазина и возвращает снимок покупки.
func (s *Service) RequestReturnView(
	ctx context.Context,
	buyerID ids.UUID,
	id ids.UUID,
	tenant ids.TenantID,
	reason checkout.ReturnReason,
) (ViewResult, error) {
	state, err := s.RequestReturn(ctx, buyerID, id, tenant, reason)
	return s.PrepareCheckoutView(ctx, buyerID, state, err)
}
