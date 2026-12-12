package reference

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

const (
	maxReferenceReviewBody = 512 << 10
	// ReviewTimeout ограничивает один массовый пересмотр.
	ReviewTimeout = 25 * time.Second
)

// ErrReferenceReviewTimeout требует перечитать результат перед новым выбором, а не повторять решение автоматически.
var ErrReferenceReviewTimeout = errs.New(
	errs.Unavailable,
	"reference.review_timeout",
	"время решения истекло; перечитайте кандидатов перед новым выбором",
)

func dictionaryRevisionETag(revision int64) string {
	return `"reference-` + strconv.FormatInt(revision, 10) + `"`
}

func decodeReferenceReview(w http.ResponseWriter, r *http.Request) (appreference.ReviewCommand, error) {
	var raw json.RawMessage
	if err := httpkit.DecodeLimited(w, r, &raw, maxReferenceReviewBody); err != nil {
		return appreference.ReviewCommand{}, err
	}
	// Общий строгий разбор документа запрещает повторные ключи до декодирования DTO.
	if _, err := referenceImportNode(raw); err != nil {
		return appreference.ReviewCommand{}, err
	}
	var request referenceReviewRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || request.Selection == nil {
		err := httpkit.ErrInvalidBody.WithMessage("нужны status и selection известной формы")
		return appreference.ReviewCommand{}, err
	}
	selection := reference.ReviewSelection{Mode: request.Selection.Mode}
	target := &selection.IDs
	source := request.Selection.IDs
	if selection.Mode == reference.ReviewAllCandidates {
		if request.Selection.IDs != nil {
			return appreference.ReviewCommand{}, reference.ErrInvalid
		}
		source = request.Selection.ExcludedIDs
		target = &selection.ExcludedIDs
	} else if request.Selection.ExcludedIDs != nil {
		return appreference.ReviewCommand{}, reference.ErrInvalid
	}
	if err := json.Unmarshal(source, target); err != nil || *target == nil {
		return appreference.ReviewCommand{}, httpkit.ErrInvalidBody.WithMessage("выбор требует массив идентификаторов")
	}
	command := appreference.ReviewCommand{Status: request.Status, Selection: selection}
	if request.Reason != nil {
		if err := json.Unmarshal(request.Reason, &command.Meta.Reason); err != nil ||
			bytes.Equal(bytes.TrimSpace(request.Reason), []byte("null")) {
			return appreference.ReviewCommand{}, httpkit.ErrInvalidBody.WithMessage("reason — строка")
		}
	}
	return command, nil
}
