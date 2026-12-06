package httpapi

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/prometheus/client_golang/prometheus"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

const (
	// maxResolveBody — потолок тела resolve из контракта реестра.
	maxResolveBody = 4 << 10
	// scopeGlobal — общий реестр; частные записи магазинов — следующий этап.
	scopeGlobal = "global"
	// unknownDictionary — метка метрики для запроса, чей словарь не подтверждён.
	unknownDictionary = "unknown"
)

var (
	// ErrIfMatchRequired — правка записи без ревизии, на которую она опирается.
	ErrIfMatchRequired = errs.New(
		errs.Invalid,
		"reference.if_match_required",
		"нужен заголовок If-Match с ревизией записи",
	)
	// ErrScopeUnsupported — снимок частного слоя магазина появится вместе с частными записями.
	ErrScopeUnsupported = errs.New(errs.Invalid, "reference.scope_unsupported", "поддерживается только scope=global")
	// referenceSources — кто может завести запись через API; поставка идёт командой.
	referenceSources = map[reference.Source]bool{
		reference.SourceOperator: true,
		reference.SourceCatalog:  true,
	}
)

type referenceHandlers struct {
	service  *appreference.Service
	resolves *prometheus.CounterVec
}

// referenceReader пускает к чтению реестра по токену читателя без прав
// оператора; любой другой доступ проверяет операторская защита guarded.
func referenceReader(token string, guarded, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		presented, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if found && token != "" && subtle.ConstantTimeCompare([]byte(presented), []byte(token)) == 1 {
			next(w, r)
			return
		}
		guarded(w, r)
	}
}
