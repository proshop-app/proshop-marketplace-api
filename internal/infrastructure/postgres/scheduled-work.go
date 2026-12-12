package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const (
	claimScheduledWork = `INSERT INTO job_leases (name, holder, until)
    VALUES ($1, 'scheduled', now() + make_interval(secs => $2))
    ON CONFLICT (name) DO UPDATE SET until = EXCLUDED.until, holder = EXCLUDED.holder
    WHERE job_leases.until <= now()`

	// intervalTaken — интервал ещё действует: реплика узнаёт это чтением, без пишущей команды.
	intervalTaken = `SELECT EXISTS (SELECT 1 FROM job_leases WHERE name = $1 AND until > now())`

	releaseScheduledWork = `UPDATE job_leases SET until = now() WHERE name = $1`
)

// ScheduledWork сочетает исключительное владение с общим интервалом между стартами реплик.
// Advisory lock не даёт истёкшему интервалу запустить второй долгий проход.
type ScheduledWork struct {
	lock     *core.SessionLock
	source   *core.ConnectionSource
	name     string
	interval time.Duration
}

// NewScheduledWork привязывает общее расписание к часам базы, без ожидания занятого
// владельца: интервал берётся пулом класса, блокировка прохода — прямым сеансом.
func NewScheduledWork(
	pool *core.ClassPool,
	sessions *core.DirectSessions,
	name string,
	interval time.Duration,
) *ScheduledWork {
	return &ScheduledWork{
		lock:     core.NewSessionLock(sessions, name),
		source:   core.NewConnectionSource(pool),
		name:     name,
		interval: interval,
	}
}

// WithLock пропускает уже выполненный интервал, включая старты реплик с разными фазами таймера.
// Интервал берётся первым обычным запросом пула: реплика, которой интервал не достался,
// не открывает прямой сеанс под advisory lock. Его открывает только тот, кто
// работает, и только на время прохода; блокировка не даёт следующему интервалу запустить
// второй долгий проход, пока идёт прежний.
func (s *ScheduledWork) WithLock(ctx context.Context, run func(context.Context) error) error {
	claimed, err := s.claim(ctx)
	if err != nil {
		return err
	}
	if !claimed {
		return ports.ErrRebuildBusy
	}
	return s.lock.WithLock(ctx, run)
}

// Release возвращает интервал после прерванного прохода.
func (s *ScheduledWork) Release(ctx context.Context) error {
	return s.source.WithNativeConnection(ctx, func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, releaseScheduledWork, s.name)
		return err
	})
}

// claim — интервал берёт первая реплика после его истечения по часам базы. Действующий
// интервал реплика узнаёт чтением: холостая попытка не пишет в базу.
func (s *ScheduledWork) claim(ctx context.Context) (bool, error) {
	var claimed bool
	err := s.source.WithNativeConnection(ctx, func(ctx context.Context, conn *pgx.Conn) error {
		var taken bool
		if err := conn.QueryRow(ctx, intervalTaken, s.name).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return nil
		}
		tag, err := conn.Exec(ctx, claimScheduledWork, s.name, s.interval.Seconds())
		claimed = tag.RowsAffected() > 0
		return err
	})
	return claimed, err
}
