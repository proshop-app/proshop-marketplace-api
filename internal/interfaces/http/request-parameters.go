package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func checkoutPathID(r *http.Request) (ids.UUID, error) {
	id, err := ids.ParseUUID(r.PathValue("checkoutId"))
	if err != nil {
		return "", checkout.ErrNotFound.Wrap(err)
	}
	return id, nil
}

func parsePage(query url.Values, defaultLimit int, nonnegative bool) (int, int, error) {
	limit, err := pageNumber(query.Get("limit"), defaultLimit, nonnegative)
	if err != nil {
		return 0, 0, err
	}
	offset, err := pageNumber(query.Get("offset"), 0, nonnegative)
	return limit, offset, err
}

func pageNumber(raw string, fallback int, nonnegative bool) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, ErrInvalidQuery.Wrap(err)
	}
	if nonnegative && value < 0 {
		return 0, ErrInvalidQuery
	}
	return value, nil
}

// decodeLimited — строгий разбор тела со своим потолком размера.
func decodeLimited(w http.ResponseWriter, r *http.Request, out any, limit int64) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return ErrInvalidBody.WithMessage("тело больше " + strconv.FormatInt(limit, 10) + " байт")
		}
		return ErrInvalidBody.Wrap(err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		failure := ErrInvalidBody.WithMessage("после объекта в теле есть лишнее")
		if err != nil {
			return failure.Wrap(err)
		}
		return failure
	}
	return nil
}
