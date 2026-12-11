package ports

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/event"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// ErrTaskClaimConflict — задачу уже взял другой обработчик или она завершена.
var ErrTaskClaimConflict = errs.New(
	errs.Conflict,
	"messaging.task_claim_conflict",
	"задача больше не принадлежит обработчику",
)

// NewTask — задача для outbox. Пишется в той же транзакции, что и изменение,
// которое её порождает.
type NewTask struct {
	Kind     string
	TenantID ids.TenantID
	// DedupKey склеивает ещё не взятые задачи с одним ключом: пачка событий по
	// одному товару даёт одну синхронизацию.
	DedupKey string
	Payload  []byte
	// At — время постановки. AvailableAt задаёт срок отложенной задачи; ноль означает At.
	At          time.Time
	AvailableAt time.Time
}

// Task — задача, взятая из outbox на разбор.
type Task struct {
	UnknownFailures int
	ID              int64
	Kind            string
	TenantID        ids.TenantID
	Payload         []byte
	// Attempts растёт при каждом Claim и служит токеном владельца для Complete и Retry.
	Attempts  int
	CreatedAt time.Time
}

// Outbox — запись задач внутри транзакции.
type Outbox interface {
	Enqueue(ctx context.Context, task NewTask) error
	// EnqueueBatch записывает пачку одним запросом. Непустые DedupKey внутри пачки различны.
	EnqueueBatch(context.Context, []NewTask) error
}

// ClaimCursor — место на круге магазинов. Нулевое значение — круг не начат. Начатый курсор может
// стоять и на пустом магазине: общие задачи площадки (справочники, синонимы) идут с пустым
// TenantID, поэтому «круг не начат» пустой строкой не кодируется — иначе круг, дошедший до
// общей задачи, каждый раз начинался бы заново и не уходил дальше первых полос.
type ClaimCursor struct {
	Tenant  ids.TenantID
	Started bool
}

// TaskLaneGate — виды outbox с общим для реплик сроком возобновления.
type TaskLaneGate struct {
	Key   string
	Kinds []string
}

// ClaimRequest — сколько задач взять и до какого времени их держать.
type ClaimRequest struct {
	Gate TaskLaneGate
	// After — курсор круга магазинов из ClaimResult.Next прошлого взятия.
	After        ClaimCursor
	Kinds        []string
	ExcludeKinds []string
	// OrderedKinds берёт только старейшую незавершённую задачу вида на магазин, включая аренды и повторы.
	OrderedKinds []string
	// TenantSlots уменьшает квоту с учётом уже выполняющихся задач.
	TenantSlots map[ids.TenantID]int
	Now         time.Time
	Limit       int
	PerTenant   int
	LeaseUntil  time.Time
	// PreferRecent сначала пробует магазин из конца очереди готовых задач.
	PreferRecent bool
	// DeprioritizedTenants пропускает эти магазины, пока с конца очереди можно взять другой магазин.
	DeprioritizedTenants []ids.TenantID
}

// ClaimLaneVisits — сколько полос «вид × магазин» одного вида посещает взятие: стоимость взятия
// ограничена при любом числе магазинов, остаток круга обходит следующее взятие от курсора.
const ClaimLaneVisits = 128

// ClaimResult — взятые задачи и курсор круга магазинов для следующего взятия. Курсор двигается
// и при пустом взятии: обход полос ограничен, следующий продолжит с последнего посещённого.
type ClaimResult struct {
	Tasks []Task
	Next  ClaimCursor
}

// TaskResult сообщает об освобождении места исполнителя outbox.
type TaskResult struct {
	FailureReason string
	Task          Task
	Err           error
	Lag           time.Duration
}

// TaskResolution — результат с токеном аренды; NextAt задан только при повторе.
type TaskResolution struct {
	PauseKey        string
	PauseUntil      *time.Time
	UnknownFailures int
	FailureReason   string
	ID              int64
	Attempts        int
	At              time.Time
	NextAt          *time.Time
	Error           string
}

// ReadyLane — созревшая работа одного вида: сколько магазинов её ждут и с какого срока ждёт старейшая.
type ReadyLane struct {
	Kind    string
	Tenants int64
	Oldest  time.Time
}

// TaskRequeue возвращает одну задачу либо ограниченную страницу одного вида.
type TaskRequeue struct {
	ID    int64
	Kind  string
	After int64
	Limit int
	At    time.Time
}

// TaskRetryStats — число повторяемых намерений и время создания самого старого.
type TaskRetryStats struct {
	Kind   string
	Count  int64
	Oldest time.Time
}

// TaskFailure — безопасная диагностика карантина; payload и подробная ошибка остаются в базе.
type TaskFailure struct {
	ID        int64        `json:"id,string"`
	Kind      string       `json:"kind"`
	TenantID  ids.TenantID `json:"tenantId"`
	Attempts  int          `json:"attempts"`
	Reason    string       `json:"reason"`
	FailedAt  time.Time    `json:"failedAt"`
	CreatedAt time.Time    `json:"createdAt"`
}

// TaskQueue — разбор outbox. Взятая задача держится арендой: упавший
// обработчик не теряет её, после аренды её возьмёт другой.
type TaskQueue interface {
	// Claim чередует созревшие задачи магазинов по кругу от After до общего Limit, не больше
	// PerTenant на магазин; за одно взятие посещается ограниченное число магазинов.
	Claim(ctx context.Context, request ClaimRequest) (ClaimResult, error)
	// Complete отмечает задачу выполненной, только если attempts соответствует текущему Claim.
	// Отсутствующая, завершённая или взятая другим обработчиком задача — ErrTaskClaimConflict.
	Complete(ctx context.Context, id int64, attempts int, at time.Time) error
	// Retry откладывает задачу до nextAt с причиной; проверяет владельца, как Complete.
	Retry(ctx context.Context, id int64, attempts int, nextAt time.Time, reason string) error
	// Resolve сохраняет результаты пачки атомарно, проверяя владельца каждой задачи.
	Resolve(context.Context, []TaskResolution) error
	// ReadyLanes — созревшая работа по видам без аренд и отложенных повторов. Стоимость — по числу
	// полос «вид × магазин», а не задач: метрика не обходит очередь.
	ReadyLanes(context.Context, time.Time) ([]ReadyLane, error)
	RetryStats(context.Context) ([]TaskRetryStats, error)
	Failures(context.Context, int64, int) ([]TaskFailure, error)
	Requeue(context.Context, TaskRequeue) ([]int64, error)
}

// Inbox — учёт обработанных событий для дедупа.
type Inbox interface {
	// MarkProcessed отмечает событие; false — событие уже обработано.
	MarkProcessed(ctx context.Context, eventID string, at time.Time) (bool, error)
}

// ParkedEvent — сообщение, которое нельзя обработать: без магазина,
// повреждённое или исчерпавшее попытки.
type ParkedEvent struct {
	Control     event.State
	PublishedAt time.Time
	Topic       string
	Partition   int
	Offset      int64
	Key         []byte
	Headers     map[string]string
	Value       []byte
	TenantID    string
	Reason      string
	Error       string
	Attempts    int
	ParkedAt    time.Time
}

// EventDecision — сохранённый результат запроса, независимый от последующих переходов события.
type EventDecision struct {
	Fingerprint string
	Result      ParkedEvent
	ExpiresAt   time.Time
}

// ParkedEvents — отравленные сообщения.
type ParkedEvents interface {
	// Decision блокирует ключ до конца транзакции, в том числе если записи ещё нет.
	Decision(ctx context.Context, key string, now time.Time) (EventDecision, bool, error)
	SaveDecision(ctx context.Context, key string, decision EventDecision) error
	// Park сохраняет сообщение; повтор той же позиции топика ничего не меняет.
	Park(ctx context.Context, event ParkedEvent) error
	Get(ctx context.Context, id int64) (ParkedEvent, error)
	List(ctx context.Context, filter EventFilter) ([]ParkedEvent, int, error)
	Update(ctx context.Context, aggregate *event.Event, failure string, attempts int) error
}

// EventFilter — стабильная пагинация по id, необязательные точные фильтры.
type EventFilter struct {
	Limit    int
	Offset   int
	TenantID string
	Status   string
	Topic    string
	Reason   string
}

// PurgeRequest — границы чистки служебных записей.
type PurgeRequest struct {
	BulkBefore               time.Time
	ProcessedBefore          time.Time
	PurchaseQuarantineBefore time.Time
	ParkedBefore             time.Time
	// ChallengesBefore — проверки входа, истёкшие раньше этого времени.
	ChallengesBefore time.Time
	// CartsBefore — корзины, просроченные раньше этого времени.
	CartsBefore     time.Time
	PromotionBefore time.Time
	Batch           int
}

// PurgeResult — сколько записей удалено.
type PurgeResult struct {
	BulkApprovals        int64
	RevalidationFailures int64
	Processed            int64
	PurchaseQuarantine   int64
	Parked               int64
	Challenges           int64
	Carts                int64
	PromotionViews       int64
}

// Retention — чистка служебных записей по сроку.
type Retention interface {
	Purge(ctx context.Context, request PurgeRequest) (PurgeResult, error)
}

// ClaimAfter — курсор круга сразу за магазином tenant.
func ClaimAfter(tenant ids.TenantID) ClaimCursor {
	return ClaimCursor{Tenant: tenant, Started: true}
}
