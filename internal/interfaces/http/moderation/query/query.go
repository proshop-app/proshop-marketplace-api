// Package query разбирает HTTP-фильтры модерации.
package query

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Filter разбирает значения фильтра операторской выдачи.
func Filter(r *http.Request, verdict bool) (moderation.Filter, error) {
	q := r.URL.Query()
	f := moderation.Filter{Status: moderation.Status(q.Get("status")), Source: q.Get("source")}
	f.Order = q.Get("order")
	f.Reason = q.Get("reason")
	f.DecidedBy = q.Get("decidedBy")
	if f.Order != "" && f.Order != "oldest" && f.Order != "newest" {
		return f, moderation.ErrInvalid
	}
	if f.DecidedBy != "" && f.DecidedBy != moderation.Rule && f.DecidedBy != moderation.Operator {
		return f, moderation.ErrInvalid
	}
	var err error
	f.Limit, err = httpkit.IntParam(q.Get("limit"))
	if err != nil {
		return f, moderation.ErrInvalid
	}
	f.Offset, err = httpkit.IntParam(q.Get("offset"))
	if err != nil || f.Offset < 0 || f.Limit < 0 || f.Limit > 200 {
		return f, moderation.ErrInvalid
	}
	if q.Get("tenantId") != "" {
		f.TenantID, err = ids.ParseTenantID(q.Get("tenantId"))
		if err != nil {
			return f, moderation.ErrInvalid
		}
	}
	if f.Source != "" && f.Source != moderation.Rule && f.Source != moderation.Operator {
		return f, moderation.ErrInvalid
	}
	if verdict {
		if f.Status != moderation.Allowed && f.Status != moderation.Pending && f.Status != moderation.Rejected {
			return f, moderation.ErrInvalid
		}
	} else {
		switch f.Status {
		case "":
			f.Status = moderation.Open
		case "all":
			f.Status = ""
		case moderation.Open, moderation.Allowed, moderation.Rejected, moderation.Superseded:
		default:
			return f, moderation.ErrInvalid
		}
	}
	return f, nil
}
