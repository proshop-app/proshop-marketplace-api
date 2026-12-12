package core

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

const (
	indexRebuildLockName      = "uno:marketplace:offer-index-rebuild"
	acquireIndexRebuildLock   = "SELECT pg_try_advisory_lock(hashtextextended($1, 0))"
	indexRebuildProbeInterval = time.Second
)

// SessionLock держит именованную advisory lock для CLI и фоновых процессов.
// Работа под ней идёт многими транзакциями, поэтому блокировка сеансовая и держится
// отдельным прямым сеансом: он не занимает квоту пулов и закрывается после работы.
type SessionLock struct {
	name     string
	sessions *DirectSessions
}

// NewIndexRebuildLock привязывает владение к отдельному прямому сеансу PostgreSQL.
func NewIndexRebuildLock(sessions *DirectSessions) *SessionLock {
	return NewSessionLock(sessions, indexRebuildLockName)
}

// NewSessionLock создаёт блокировку с заданным именем на отдельном прямом сеансе.
func NewSessionLock(sessions *DirectSessions, name string) *SessionLock {
	return &SessionLock{sessions: sessions, name: name}
}

// WithLock не ждёт занятую блокировку: фоновый цикл повторит попытку позже.
func (l *SessionLock) WithLock(ctx context.Context, run func(context.Context) error) error {
	session, err := l.sessions.open(ctx)
	if err != nil {
		return err
	}
	defer closeSession(ctx, session)

	if err := acquireSessionLock(ctx, session, l.name); err != nil {
		return err
	}

	// Вызывающий получает отмену при потере владельца и при остановке процесса.
	work, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	defer func() {
		cancel()
		<-stopped
	}()
	safego.Run(
		"postgres.lock-probe",
		func() error {
			defer close(stopped)
			return watchSession(work, session, cancel)
		},
		func(err error) {
			if err != nil {
				cancel()
			}
		},
	)

	if err := run(work); err != nil {
		return err
	}

	return work.Err()
}

func acquireSessionLock(ctx context.Context, session *pgx.Conn, name string) error {
	var acquired bool
	if err := session.QueryRow(ctx, acquireIndexRebuildLock, name).Scan(&acquired); err != nil {
		return fmt.Errorf("блокировка пересборки индекса: %w", err)
	}

	if !acquired {
		return ports.ErrRebuildBusy
	}
	return nil
}

func watchSession(ctx context.Context, session *pgx.Conn, cancel context.CancelFunc) error {
	ticker := time.NewTicker(indexRebuildProbeInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			probe, stop := context.WithTimeout(ctx, indexRebuildProbeInterval)
			err := session.Ping(probe)
			stop()

			if err != nil {
				if ctx.Err() == nil {
					slog.WarnContext(ctx, "Потерян прямой сеанс блокировки PostgreSQL", "err", err)
				}
				cancel()
				return nil
			}
		}
	}
}
