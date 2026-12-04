package catalogitem

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/variantref"
)

// VariantContentSource читает разрешённый контент выбранных SKU по одному снимку.
type VariantContentSource interface {
	CopyableVariants(context.Context, ids.TenantID, int64, []VariantSourceKey) (map[int]VariantSourceContent, error)
}

// VariantSourceKey задаёт строку пачки и актуальную версию источника.
type VariantSourceKey struct {
	TaxonomyVersion int64
	Position        int
	TenantID        string
	ProductID       string
	Version         int64
}

// VariantSourceContent содержит галерею и описание разрешившего магазина.
type VariantSourceContent struct {
	Images      []string
	Description string
}

// VariantCopyRequest перечисляет контент, который магазин собирается импортировать.
type VariantCopyRequest struct {
	RowKey      string   `json:"rowKey"`
	SourceRef   string   `json:"sourceRef"`
	Images      []string `json:"images,omitempty"`
	Description *string  `json:"description,omitempty"`
}

// VariantCopyFailure привязывает отказ к строке формы.
type VariantCopyFailure struct {
	RowKey string `json:"rowKey"`
	Code   string `json:"code"`
}

// VariantCopyResult разрешает целую пачку при отсутствии ошибок.
type VariantCopyResult struct {
	Allowed bool                 `json:"allowed"`
	Errors  []VariantCopyFailure `json:"errors"`
}

// SetVariantSources подключает чтение SKU и расшифровку ссылок движка.
func (c *ContentCopy) SetVariantSources(source VariantContentSource, token string) {
	c.variants = source
	c.refs = variantref.New(token)
}

// AllowsVariants проверяет разрешения для всех строк перед записью магазина.
func (c *ContentCopy) AllowsVariants(
	ctx context.Context, tenant, item string, rows []VariantCopyRequest,
) (VariantCopyResult, error) {
	var result VariantCopyResult
	tenantID, err := ids.ParseTenantID(tenant)
	if err != nil {
		return result, err
	}
	itemID, err := taxonomy.ParseItemID(item)
	if err != nil || len(rows) == 0 || len(rows) > variantref.MaxBatch || !validCopyRows(rows) {
		return result, catalog.ErrItemInvalid
	}
	if c.variants == nil {
		return result, catalog.ErrVariantSourceUnavailable
	}
	keys := make([]VariantSourceKey, 0, len(rows))
	for position, row := range rows {
		ref, err := c.refs.Open(tenant, item, row.SourceRef)
		if err != nil {
			continue
		}
		source, product, valid := variantref.DecodeID(ref.ID)
		if !valid || source == tenant {
			continue
		}
		keys = append(keys, VariantSourceKey{
			Position:        position,
			TaxonomyVersion: ref.TaxonomyVersion,
			TenantID:        source,
			ProductID:       product,
			Version:         ref.Version,
		})
	}
	var contents map[int]VariantSourceContent
	if len(keys) > 0 {
		contents, err = c.variants.CopyableVariants(ctx, tenantID, itemID, keys)
		if err != nil {
			return result, err
		}
	}
	result.Errors = []VariantCopyFailure{}
	for position, row := range rows {
		content, found := contents[position]
		if !found || !allowsRowContent(row, content) {
			result.Errors = append(result.Errors, VariantCopyFailure{
				RowKey: row.RowKey,
				Code:   "catalog.variant_content_denied",
			})
		}
	}
	result.Allowed = len(result.Errors) == 0
	return result, nil
}

func validCopyRows(rows []VariantCopyRequest) bool {
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		if row.RowKey == "" || len(row.RowKey) > 128 || strings.ContainsFunc(row.RowKey, unicode.IsControl) ||
			seen[row.RowKey] || len(row.SourceRef) > variantref.MaxRefBytes ||
			len(row.Images) == 0 && row.Description == nil {
			return false
		}
		for _, image := range row.Images {
			if !catalog.ValidItemImage(image) {
				return false
			}
		}
		seen[row.RowKey] = true
	}
	return true
}

func allowsRowContent(row VariantCopyRequest, current VariantSourceContent) bool {
	if row.Description != nil && (current.Description == "" || *row.Description != current.Description) {
		return false
	}
	for _, image := range row.Images {
		if !slices.Contains(current.Images, image) {
			return false
		}
	}
	return true
}
