package core

import "errors"

// KeepRowsCloseError сохраняет ошибку Close вместе с ошибкой чтения при досрочном выходе.
func KeepRowsCloseError(err *error, closeErr error) {
	if *err == nil {
		*err = closeErr
	} else if closeErr != nil {
		*err = errors.Join(*err, closeErr)
	}
}
