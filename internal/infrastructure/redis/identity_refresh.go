package redis

import (
	"context"
	"encoding/json"
	"time"

	goredis "github.com/redis/go-redis/v9"

	appidentity "github.com/proshop-app/proshop-marketplace/internal/application/identity"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
)

const refreshWait = 8 * time.Second

var (
	activeIdentityRefresh = goredis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if not raw then return 0 end
local doc = cjson.decode(raw)
if doc.record.LocalID == ARGV[1] then return 1 end
return 0
`)

	claimIdentityRefresh = goredis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if not raw then return {0, ''} end
local doc = cjson.decode(raw)
if ARGV[2] ~= '' and doc.record.LocalID ~= ARGV[2] then return {0, ''} end
local now = redis.call('TIME')
local millis = tonumber(now[1]) * 1000 + math.floor(tonumber(now[2]) / 1000)
if doc.owner ~= '' and doc.claimedAt and millis - doc.claimedAt < tonumber(ARGV[3]) then
    return {2, ''}
end
doc.owner = ARGV[1]
doc.claimedAt = millis
redis.call('SET', KEYS[1], cjson.encode(doc), 'KEEPTTL')
return {1, cjson.encode(doc.record)}
`)
	finishIdentityRefresh = goredis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if not raw then return 0 end
local doc = cjson.decode(raw)
if doc.owner ~= ARGV[1] then return 0 end
redis.call('SET', KEYS[1], ARGV[2], 'KEEPTTL')
return 1
`)
	discardIdentityRefresh = goredis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if not raw then return 1 end
local doc = cjson.decode(raw)
if doc.owner ~= ARGV[1] then return 0 end
redis.call('DEL', KEYS[1])
return 1
`)
)

// IdentityRefreshes — новый namespace; старые opaque access-сессии не принимаются.
type IdentityRefreshes struct {
	client *goredis.Client
	prefix string
}

type buyerRefreshJSON struct {
	Record ports.IdentityRefresh `json:"record"`
	Owner  string                `json:"owner"`
}

// NewIdentityRefreshes отделяет записи разных backend-клиентов.
func NewIdentityRefreshes(client *goredis.Client, prefix string) *IdentityRefreshes {
	return &IdentityRefreshes{
		client: client,
		prefix: prefix + "identity:refresh:",
	}
}

// Save пишет только refresh и метаданные с абсолютным TTL.
func (s *IdentityRefreshes) Save(ctx context.Context, hash string, record ports.IdentityRefresh) error {
	encoded, err := json.Marshal(buyerRefreshJSON{Record: record})
	if err != nil {
		return ErrUnavailable
	}

	args := goredis.SetArgs{
		Mode:     "NX",
		ExpireAt: record.ExpiresAt,
	}
	if err := s.client.SetArgs(ctx, s.prefix+hash, encoded, args).Err(); err != nil {
		return ErrUnavailable
	}

	return nil
}

// Claim ждёт владельца обмена. По истечении отметки прежний refresh можно повторить.
func (s *IdentityRefreshes) Claim(
	ctx context.Context,
	hash, owner string,
	expected string,
) (ports.IdentityRefresh, error) {
	deadline := time.NewTimer(refreshWait)
	defer deadline.Stop()

	for {
		result, err := claimIdentityRefresh.Run(
			ctx,
			s.client,
			[]string{s.prefix + hash},
			owner,
			expected,
			refreshWait.Milliseconds(),
		).Slice()
		if err != nil || len(result) != 2 {
			if ctx.Err() != nil {
				return ports.IdentityRefresh{}, ctx.Err()
			}

			return ports.IdentityRefresh{}, ErrUnavailable
		}

		status, ok := result[0].(int64)
		if !ok {
			return ports.IdentityRefresh{}, ErrUnavailable
		}
		if status == 0 {
			return ports.IdentityRefresh{}, identity.ErrUnauthorized
		}
		if status == 1 {
			var record ports.IdentityRefresh
			raw, ok := result[1].(string)
			if !ok || json.Unmarshal([]byte(raw), &record) != nil {
				return ports.IdentityRefresh{}, ErrUnavailable
			}

			return record, nil
		}

		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()

			return ports.IdentityRefresh{}, ctx.Err()
		case <-deadline.C:
			timer.Stop()

			return ports.IdentityRefresh{}, appidentity.ErrRefreshBusy
		case <-timer.C:
		}
	}
}

// Finish — CAS без продления TTL; logout/удаление не воскресит запись.
func (s *IdentityRefreshes) Finish(ctx context.Context, hash, owner string, record ports.IdentityRefresh) error {
	encoded, err := json.Marshal(buyerRefreshJSON{Record: record})
	if err != nil {
		return ErrUnavailable
	}

	result, err := finishIdentityRefresh.Run(ctx, s.client, []string{s.prefix + hash}, owner, string(encoded)).Int()
	if err != nil {
		return ErrUnavailable
	}
	if result != 1 {
		return identity.ErrUnauthorized
	}

	return nil
}

// Discard закрывает сессию, если обмен ещё принадлежит этому владельцу.
func (s *IdentityRefreshes) Discard(ctx context.Context, hash, owner string) error {
	result, err := discardIdentityRefresh.Run(ctx, s.client, []string{s.prefix + hash}, owner).Int()
	if err != nil {
		return ErrUnavailable
	}
	if result != 1 {
		return appidentity.ErrRefreshBusy
	}

	return nil
}

// Active проверяет наличие сессии и принадлежность текущему оператору.
func (s *IdentityRefreshes) Active(ctx context.Context, hash, expected string) (bool, error) {
	result, err := activeIdentityRefresh.Run(ctx, s.client, []string{s.prefix + hash}, expected).Int()
	if err != nil {
		return false, ErrUnavailable
	}
	return result == 1, nil
}
