package checkout

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Encoder представляет одну покупку для выдачи без повторной сериализации.
type Encoder func(View) ([]byte, error)

// OrderListView содержит уже представленные покупки и диагностику страницы.
type OrderListView struct {
	ReadDiagnostics
	Items          [][]byte
	Next           checkout.ListCursor
	Issues         []ReadIssue
	SellerFailures map[ids.TenantID]error
}

// PurchaseViews готовит страницу заказов для покупателя.
func (s *Service) PurchaseViews(
	ctx context.Context,
	buyerID, after ids.UUID,
	encode Encoder,
) (OrderListView, error) {
	purchases, err := s.Purchases(ctx, buyerID, after)
	if err != nil {
		return OrderListView{}, err
	}
	page := ListPage[checkout.State]{
		ReadDiagnostics: purchases.ReadDiagnostics,
		Items:           make([]checkout.State, 0, len(purchases.Items)),
		Next:            purchases.Next,
	}
	for _, purchase := range purchases.Items {
		page.Items = append(page.Items, purchase.State())
	}
	return s.OrderListSnapshot(ctx, page, false, encode)
}

// OperatorViews готовит страницу оператора с причинами пропуска повреждённых покупок.
func (s *Service) OperatorViews(
	ctx context.Context,
	after checkout.ListCursor,
	stuck bool,
	encode Encoder,
) (OrderListView, error) {
	page, err := s.OperatorList(ctx, after, stuck)
	if err != nil {
		return OrderListView{}, err
	}
	return s.OrderListSnapshot(ctx, page, true, encode)
}

// OrderListSnapshot читает продавцов пачкой и изолирует нечитаемые покупки.
func (s *Service) OrderListSnapshot(
	ctx context.Context,
	page ListPage[checkout.State],
	operator bool,
	encode Encoder,
) (OrderListView, error) {
	sellers, err := s.Sellers(ctx, page.Items)
	if err != nil {
		return OrderListView{}, err
	}

	response := OrderListView{Items: make([][]byte, 0, len(page.Items)), Next: page.Next}
	for _, state := range page.Items {
		view, err := Snapshot(state)
		if err == nil {
			view.setSellers(sellers.Items)
			var raw []byte
			raw, err = encode(view)
			if err == nil {
				response.Items = append(response.Items, raw)
				continue
			}
		}
		issues := page.ReportReadRenderingFailure(ctx, state, err)
		if operator {
			page.Issues = append(page.Issues, issues...)
		}
	}
	if operator {
		response.Issues = page.Issues
	}
	response.ReadDiagnostics = page.ReadDiagnostics
	response.SellerFailures = sellers.Failures
	return response, nil
}
