package returns

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	// Хватает на выбор магазина, смену перевозчика и несколько запросов по карте. Даже два
	// всплеска на границе окон занимают меньше штатной очереди магазина (32 места для чтений).
	readOptionsLimit  = 8
	readOptionsWindow = 10 * time.Second
)

// AdmitReadOptions делит окно между перевозчиками и точками сдачи одного покупателя.
func (s *Service) AdmitReadOptions(ctx context.Context, subject string) error {
	allowed, retry, err := s.limiter.Allow(ctx, "return-read:"+subject, readOptionsLimit, readOptionsWindow)
	if err != nil {
		return err
	}
	if !allowed {
		wait := max(time.Second, (retry + time.Second - 1).Truncate(time.Second))
		return returns.ErrLimited.WithMessage("Слишком много запросов возврата. Повторите через " + wait.String())
	}
	return nil
}

// Carriers проверяет владельца группы и запрашивает список у её продавца.
func (s *Service) Carriers(
	ctx context.Context, buyer, purchase ids.UUID, tenant ids.TenantID,
) ([]delivery.Carrier, error) {
	group, err := s.reader.BuyerGroup(ctx, buyer, purchase, tenant)
	if err != nil {
		return nil, err
	}
	carriers, err := s.shops.ReturnCarriers(ctx, group, buyer)
	return carriers, shopError(ctx, group, err)
}
