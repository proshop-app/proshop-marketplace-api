package http

import (
	"net/http"
	"strconv"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

type itemSummaryReply struct {
	ID       string             `json:"itemId"`
	Name     string             `json:"name"`
	Category string             `json:"categoryId"`
	Brand    *catalog.ItemBrand `json:"brand"`
	Model    *string            `json:"model"`
	Article  *string            `json:"manufacturerArticle"`
	Image    *string            `json:"imageUrl"`
	Sellers  int                `json:"sellersCount"`
	State    string             `json:"state"`
	Target   *string            `json:"mergedIntoItemId"`
	Version  string             `json:"version"`
}

type mergeJobReply struct {
	ID     string  `json:"jobId"`
	Source string  `json:"sourceItemId"`
	Target *string `json:"targetItemId"`
	Moved  int     `json:"moved"`
	Status string  `json:"status"`
}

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
		writeError(w, r, err)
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

func conflictReply(i catalog.ItemConflict) map[string]any {
	status := "open"
	var resolution map[string]any
	if i.Resolved != nil {
		status = "resolved"
		resolution = map[string]any{"action": i.Action, "itemId": i.Target}
	}
	candidates := []string{}
	if i.Reason == "identity_mismatch" {
		candidates = append(candidates, decimal(i.Requested))
	}
	return map[string]any{
		"id":               decimal(i.ID),
		"productRevision":  decimal(i.Revision),
		"requestedItemId":  decimal(i.Requested),
		"tenantId":         i.Key.Tenant,
		"productId":        i.Key.Product,
		"candidateItemIds": candidates,
		"reason":           i.Reason,
		"evidence": map[string]any{
			"categoryId":          i.Evidence.CategoryID,
			"brand":               i.Evidence.Brand,
			"model":               i.Evidence.Model,
			"manufacturerArticle": i.Evidence.ManufacturerArticle,
			"barcodes":            i.Evidence.Barcodes,
			"axes":                map[string]string{},
		},
		"status":     status,
		"version":    decimal(i.Version),
		"createdAt":  i.Created.UTC(),
		"updatedAt":  i.Updated.UTC(),
		"resolution": resolution,
		"resolvedAt": i.Resolved,
		"resolvedBy": i.Operator,
	}
}
