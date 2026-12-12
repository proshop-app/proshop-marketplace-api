package catalogitem

import (
	"net/http"
	"strconv"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func decimal(n int64) string { return strconv.FormatInt(n, 10) }

func nullableNumber(id *int64) *string {
	if id == nil {
		return nil
	}
	v := decimal(*id)
	return &v
}

func itemSummary(i catalog.ItemRecord) itemSummaryReply {
	return itemSummaryReply{
		ID:       decimal(i.ID),
		Name:     i.Name,
		Category: i.CategoryID,
		Brand:    i.Brand,
		Model:    i.Model,
		Article:  i.ManufacturerArticle,
		Image:    i.ImageURL,
		Sellers:  i.Sellers,
		State:    i.State,
		Target:   nullableNumber(i.Target),
		Version:  decimal(i.Version),
	}
}

func sendItem(w http.ResponseWriter, r *http.Request, i catalog.ItemRecord, err error) {
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	var job *string
	if i.Pending {
		v := decimal(i.ID)
		job = &v
	}
	reply := struct {
		itemSummaryReply
		Description *string                `json:"description"`
		Images      []string               `json:"images"`
		Barcodes    []string               `json:"barcodes"`
		Attributes  catalog.ItemAttributes `json:"attributes"`
		Created     time.Time              `json:"createdAt"`
		Updated     time.Time              `json:"updatedAt"`
		Job         *string                `json:"mergeJobId"`
	}{itemSummary(i), i.Description, i.Images, i.Barcodes, i.Attributes, i.Created.UTC(), i.Updated.UTC(), job}
	w.Header().Set("ETag", strconv.Quote(decimal(i.Version)))
	httpkit.WriteJSON(w, http.StatusOK, reply)
}

func mergeJob(i catalog.ItemRecord) mergeJobReply {
	status := "done"
	if i.Pending {
		status = "queued"
		if i.Moved > 0 {
			status = "running"
		}
	}
	return mergeJobReply{
		ID:     decimal(i.ID),
		Source: decimal(i.ID),
		Target: nullableNumber(i.Target),
		Moved:  i.Moved,
		Status: status,
	}
}
