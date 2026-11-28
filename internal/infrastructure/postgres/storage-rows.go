package postgres

import "errors"

// При досрочном выходе Close может вернуть отдельную ошибку чтения.
func keepRowsCloseError(err *error, closeErr error) {
	if *err == nil {
		*err = closeErr
	} else if closeErr != nil {
		*err = errors.Join(*err, closeErr)
	}
}
