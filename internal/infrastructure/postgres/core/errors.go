package core

import "github.com/proshop-app/proshop-marketplace/pkg/errs"

// ErrUnavailable означает потерю связи с хранилищем.
var ErrUnavailable = errs.New(errs.Unavailable, "storage.unavailable", "хранилище недоступно")

var errBatchConnection = errs.New(
	errs.Internal,
	"storage.batch_connection",
	"пакетная запись требует соединения транзакции",
)
