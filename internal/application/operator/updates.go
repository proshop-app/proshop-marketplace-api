package operator

import (
	"context"
	"sync"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

const updatesTTL = 5 * time.Second

var (
	errUpdatesUnavailable = errs.New(errs.Unavailable, "operator.updates_unavailable", "Не удалось прочитать очереди.")
	errInvalidArrivals    = errs.New(
		errs.Invalid,
		"operator.invalid_arrivals",
		"Некорректный раздел или период поступлений.",
	)
)

// Updates объединяет параллельные обращения к сводке в пределах процесса.
type Updates struct {
	reader  ports.OperatorUpdatesReader
	clock   ports.Clock
	mu      sync.Mutex
	current ports.OperatorUpdates
	expires time.Time
}

// NewUpdates создаёт короткий кэш общей сводки.
func NewUpdates(reader ports.OperatorUpdatesReader, clock ports.Clock) *Updates {
	return &Updates{reader: reader, clock: clock}
}

// Snapshot возвращает актуальную сводку или читает её после истечения кэша.
func (s *Updates) Snapshot(ctx context.Context) (ports.OperatorUpdates, error) {
	if s == nil {
		return ports.OperatorUpdates{}, errUpdatesUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.clock.Now().Before(s.expires) {
		return s.current, nil
	}
	if err := ctx.Err(); err != nil {
		return ports.OperatorUpdates{}, errUpdatesUnavailable.Wrap(err)
	}

	snapshot, err := s.reader.ReadOperatorUpdates(ctx)
	if err != nil {
		return ports.OperatorUpdates{}, errUpdatesUnavailable.Wrap(err)
	}
	s.current = snapshot
	s.expires = s.clock.Now().Add(updatesTTL)
	return snapshot, nil
}

// Arrivals считает поступления в интервале между просмотренным и текущим снимками.
func (s *Updates) Arrivals(
	ctx context.Context, section ports.OperatorList, after, through int64,
) (int64, error) {
	if s == nil {
		return 0, errUpdatesUnavailable
	}
	validSection := section == ports.OperatorParticipants || section == ports.OperatorModeration
	if after <= 0 || through <= after || !validSection {
		return 0, errInvalidArrivals
	}

	count, err := s.reader.CountOperatorArrivals(ctx, section, time.UnixMicro(after), time.UnixMicro(through))
	if err != nil {
		return 0, errUpdatesUnavailable.Wrap(err)
	}

	return count, nil
}
