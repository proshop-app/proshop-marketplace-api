package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	txport "github.com/proshop-app/proshop-marketplace/internal/application/ports/transaction"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/transaction"
)

// UnitOfWork — транзакция PostgreSQL на каждый вызов Do.
type UnitOfWork struct {
	source       *core.ConnectionSource
	repositories repositoryConfig
}

// scope собирает репозитории, работающие с одной сессией.
type scope struct {
	repositorySession
	catalogRepositories
	policyRepositories
}

type repositoryConfig struct {
	snapshots *snapshots
	wake      ports.WorkSignal
}

type repositorySession struct {
	hooks      txport.CommitHooks
	work       ports.WorkHints
	db         *gorm.DB
	connection *core.Connection
	config     *repositoryConfig
	taxonomy   *Taxonomy
	moderation *ModerationRules
}

type catalogRepositories struct{ session *repositorySession }
type policyRepositories struct{ session *repositorySession }

// NewUnitOfWork — UnitOfWork поверх одного пула с общими снимками всех его транзакций:
// CLI и тесты, где классы нагрузки не разделяются.
func NewUnitOfWork(pool *pgxpool.Pool) *UnitOfWork {
	return NewUnitOfWorkWithSignal(pool, nil)
}

// NewUnitOfWorkWithSignal подключает уведомления очереди к транзакциям одного пула.
func NewUnitOfWorkWithSignal(pool *pgxpool.Pool, wake ports.WorkSignal) *UnitOfWork {
	return newUnitOfWork(core.NewConnectionSource(core.Single(pool)), wake)
}

// NewUnitOfWorkByClass выбирает пул и его сроки по классу нагрузки из контекста.
func NewUnitOfWorkByClass(pools *core.Pools, wake ports.WorkSignal) *UnitOfWork {
	return newUnitOfWork(core.NewRoutedConnectionSource(pools), wake)
}

// Do выполняет операцию в транзакции, затем уведомляет очередь и наблюдателей.
func (u *UnitOfWork) Do(ctx context.Context, fn func(ctx context.Context, tx ports.Tx) error) error {
	var current *scope
	return transaction.Run(
		ctx,
		u.source,
		func(ctx context.Context, connection *core.Connection) error {
			current = newScope(connection.ORM(), connection, &u.repositories)
			return fn(ctx, current)
		},
		func() {
			current.publish()
		},
	)
}

func newUnitOfWork(source *core.ConnectionSource, wake ports.WorkSignal) *UnitOfWork {
	return &UnitOfWork{
		source: source,
		repositories: repositoryConfig{
			snapshots: &snapshots{},
			wake:      wake,
		},
	}
}

func newScope(db *gorm.DB, connection *core.Connection, config *repositoryConfig) *scope {
	current := &scope{
		repositorySession: repositorySession{
			db:         db,
			connection: connection,
			config:     config,
		},
	}
	current.catalogRepositories.session = &current.repositorySession
	current.policyRepositories.session = &current.repositorySession
	return current
}

func (s *repositorySession) publish() {
	if len(s.work) > 0 {
		s.config.wake.Notify(s.work)
	}
	s.hooks.Notify()
}

func (s *repositorySession) markWork(kind string, next time.Time) {
	if s.config.wake == nil {
		return
	}
	if s.work == nil {
		s.work = ports.WorkHints{}
	}
	s.work.Add(kind, next)
}

// AfterCommit сохраняет наблюдение до фиксации транзакции.
func (s *repositorySession) AfterCommit(fn func()) { s.hooks.AfterCommit(fn) }

// Outbox связывает очередь с транзакцией и сигналом фоновой работы.
func (s *repositorySession) Outbox() ports.Outbox { return &Outbox{db: s.db, wake: s.markWork} }

// Inbox связывает дедупликацию с транзакцией.
func (s *repositorySession) Inbox() ports.Inbox { return &Inbox{db: s.db} }

// Parked связывает парковку событий с транзакцией.
func (s *repositorySession) Parked() ports.ParkedEvents { return &Parked{db: s.db} }

// Buyers связывает хранилище покупателей с транзакцией.
func (s *repositorySession) Buyers() buyer.Repository { return &Buyers{connection: s.connection} }

// Challenges связывает подтверждения входа с транзакцией.
func (s *repositorySession) Challenges() buyer.ChallengeRepository {
	return &Challenges{connection: s.connection}
}

// Carts связывает хранилище корзин с транзакцией.
func (s *repositorySession) Carts() cart.Repository { return &Carts{connection: s.connection} }

// MoneyRefunds связывает денежные возвраты с транзакцией и сигналом фоновой работы.
func (s *repositorySession) MoneyRefunds() ports.MoneyRefundStore {
	return refundWrites{db: s.db, wake: s.markWork}
}

// Returns связывает хранилище возвратов с транзакцией.
func (s *repositorySession) Returns() ports.ReturnStore { return returnWrites{db: s.db} }

// Checkouts связывает хранилище оформлений с транзакцией.
func (s *repositorySession) Checkouts() checkout.Repository { return &Checkouts{db: s.db} }

// Promotion связывает продвижение с транзакцией.
func (s *repositorySession) Promotion() promotion.Repository { return &Promotions{db: s.db} }

// BuyerFeatures возвращает репозиторий текущей транзакции.
func (s *repositorySession) BuyerFeatures() ports.BuyerFeatures {
	return &BuyerFeatures{connection: s.connection}
}

// Participants связывает хранилище участников с транзакцией.
func (s catalogRepositories) Participants() participant.Repository {
	return &Participants{db: s.session.db}
}

// TenantPurge связывает удаление данных магазина с транзакцией.
func (s catalogRepositories) TenantPurge() ports.TenantPurge { return tenantPurge{db: s.session.db} }

// Registry связывает зеркало реестра с транзакцией.
func (s catalogRepositories) Registry() participant.Registry { return &Registry{db: s.session.db} }

// Products связывает хранилище товарных проекций с транзакцией.
func (s catalogRepositories) Products() catalog.ProductRepository { return &Products{db: s.session.db} }

// Signals связывает хранилище цен и остатков с транзакцией.
func (s catalogRepositories) Signals() catalog.SignalsRepository { return &Signals{db: s.session.db} }

// StoreCards связывает карточки магазинов с транзакцией и сигналом фоновой работы.
func (s catalogRepositories) StoreCards() ports.StoreCards {
	return &StoreCards{db: s.session.db, wake: s.session.markWork}
}

// Offers связывает хранилище состояний предложений с транзакцией.
func (s catalogRepositories) Offers() ports.OfferStates { return &Offers{db: s.session.db} }

// CatalogItemLinks связывает сопоставление товаров с транзакцией.
func (s catalogRepositories) CatalogItemLinks() ports.CatalogItemLinks {
	return itemLinks{s.session.db}
}

// OfferIndexWork связывает журнал индекса предложений с транзакцией.
func (s catalogRepositories) OfferIndexWork() ports.OfferIndexWork {
	return offerIndexWork{db: s.session.db}
}

// Taxonomy собирает один репозиторий таксономии на транзакцию.
func (s policyRepositories) Taxonomy() taxonomy.Repository {
	session := s.session
	if session.taxonomy == nil {
		session.taxonomy = newTaxonomy(session.db, &session.config.snapshots.taxonomy, session.AfterCommit)
		session.taxonomy.wake = session.markWork
	}
	return session.taxonomy
}

// Reference связывает справочники с транзакцией и сигналом фоновой работы.
func (s policyRepositories) Reference() reference.Repository {
	return &References{db: s.session.db, wake: s.session.markWork}
}

// ModerationVerdicts связывает вердикты модерации с транзакцией.
func (s policyRepositories) ModerationVerdicts() moderation.VerdictRepository {
	return &ModerationVerdicts{db: s.session.db}
}

// ProjectionValidation связывает результаты проверки проекций с транзакцией.
func (s policyRepositories) ProjectionValidation() ports.ProjectionValidation {
	return &ProjectionValidation{db: s.session.db}
}

// ModerationCases связывает карточки модерации с транзакцией.
func (s policyRepositories) ModerationCases() moderation.CaseRepository {
	return &ModerationCases{db: s.session.db}
}

// ModerationDecisions связывает решения модерации с транзакцией.
func (s policyRepositories) ModerationDecisions() moderation.DecisionRepository {
	return &ModerationDecisions{db: s.session.db}
}

// ModerationRules собирает один репозиторий правил модерации на транзакцию.
func (s policyRepositories) ModerationRules() moderation.RulesRepository {
	session := s.session
	if session.moderation == nil {
		session.moderation = newModerationRules(session.db, &session.config.snapshots.moderation, session.AfterCommit)
	}
	return session.moderation
}

// ParticipantDecisions связывает решения по участникам с транзакцией.
func (s policyRepositories) ParticipantDecisions() participant.DecisionRepository {
	return &ParticipantDecisions{db: s.session.db}
}

// Revalidation связывает переоценку с транзакцией и сигналом фоновой работы.
func (s policyRepositories) Revalidation() ports.RevalidationStore {
	return &Revalidations{db: s.session.db, wake: s.session.markWork}
}

// BulkModeration связывает пакетную модерацию с транзакцией.
func (s policyRepositories) BulkModeration() ports.BulkModeration {
	return &BulkModeration{db: s.session.db}
}

// Synonyms связывает хранилище синонимов с транзакцией.
func (s policyRepositories) Synonyms() ports.SynonymRepository {
	return &searchSynonyms{db: s.session.db}
}
