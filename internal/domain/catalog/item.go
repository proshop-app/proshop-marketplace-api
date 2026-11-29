package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Источники связи магазинной карточки с номером площадки.
const (
	// ItemCreated отмечает предложение, создавшее запись площадки.
	ItemCreated  = "created"
	ItemSelected = "shop_selection"
	ItemMatched  = "exact_match"
	ItemOperator = "operator"
)

// ItemContent фиксируется при создании номера. Изменение карточки магазина его не перезаписывает.
type ItemContent struct {
	Name                string         `json:"name"`
	Description         *string        `json:"description"`
	Images              []string       `json:"images"`
	ImageURL            *string        `json:"imageUrl"`
	CategoryID          string         `json:"categoryId"`
	Brand               *ItemBrand     `json:"brand"`
	Model               *string        `json:"model"`
	ManufacturerArticle *string        `json:"manufacturerArticle"`
	Barcodes            []string       `json:"barcodes"`
	Attributes          ItemAttributes `json:"attributes"`
}

// ItemBrand хранит название бренда и известный номер словаря.
type ItemBrand struct {
	ID   *string `json:"id"`
	Name string  `json:"name"`
}

// ItemInput объединяет данные магазинной карточки и признаки для поиска совпадений.
type ItemInput struct {
	Offer             ids.OfferID
	Content           ItemContent
	Selection         taxonomy.ItemSelection
	PreviousSelection taxonomy.ItemSelection
	Root              string
	BrandKey          string
	MatchKey          string
}

// ItemCandidate представляет найденную запись для проверки связи.
type ItemCandidate struct {
	Barcode  string
	ID       int64
	BrandKey string
	Merged   bool
}

// ItemCandidates собирает текущую связь и результаты поиска по всем ключам.
type ItemCandidates struct {
	Current   int64
	Source    string
	Blocked   bool
	Requested ItemCandidate
	Exact     ItemCandidate
	Barcodes  []ItemCandidate
}

// ItemAssignment описывает итог привязки. Новый номер обозначен нулём. Пустой источник сохраняет отвязку оператора.
type ItemAssignment struct {
	ID       int64
	Source   string
	Conflict string
	MatchKey string
	Barcodes []string
}

// ItemTextKey приводит бренд и обозначение производителя к виду для сравнения.
func ItemTextKey(value string) string {
	return strings.Map(
		func(r rune) rune {
			if unicode.IsSpace(r) || unicode.In(r, unicode.Pd) || strings.ContainsRune("./\\", r) {
				return -1
			}
			return unicode.ToLower(r)
		},
		value,
	)
}

// ItemMatchKey сохраняет границы всех трёх частей ключа.
func ItemMatchKey(root, brand string, designations ...*string) string {
	if root == "" || brand == "" {
		return ""
	}
	for _, value := range designations {
		if value != nil {
			part := ItemTextKey(*value)
			if strings.ContainsFunc(part, unicode.IsDigit) {
				key := strconv.Itoa(len(root)) + ":" + root + strconv.Itoa(len(brand)) + ":" + brand + part
				sum := sha256.Sum256([]byte(key))
				return hex.EncodeToString(sum[:])
			}
		}
	}
	return ""
}

// ItemBarcode проверяет GTIN и возвращает четырнадцатизначную запись.
func ItemBarcode(value string) string {
	code, ok := ParseGTIN(strings.TrimSpace(value))
	if !ok {
		return ""
	}
	code = strings.Repeat("0", 14-len(code)) + code
	if code == "00000000000000" || strings.HasPrefix(code, "02") {
		return ""
	}
	return code
}

// AssignItem выбирает связь по снимку и кандидатам из одной пачки.
func AssignItem(input ItemInput, candidates ItemCandidates) ItemAssignment {
	current := ItemAssignment{ID: candidates.Current, Source: candidates.Source}
	if candidates.Blocked || current.Source == ItemOperator && input.Selection == input.PreviousSelection {
		return current
	}
	choice := input.Selection
	if choice > 0 {
		target := candidates.Requested
		reason := ""
		switch {
		case target.ID == 0 || target.Merged:
			reason = "unknown_item"
		case conflictingBrand(input.BrandKey, target.BrandKey):
			reason = "identity_mismatch"
		default:
			return ItemAssignment{ID: target.ID, Source: ItemSelected}
		}
		own := ItemAssignment{Source: ItemCreated, Conflict: reason}
		if current.Source == ItemCreated && input.PreviousSelection == choice {
			own.ID = current.ID
		}
		return own
	}
	if choice == taxonomy.SeparateItem {
		if current.Source == ItemCreated && input.PreviousSelection == choice {
			return current
		}
		return ItemAssignment{Source: ItemCreated}
	}
	if candidates.Exact.ID != 0 {
		if candidates.Exact.ID == current.ID {
			return current
		}
		return ItemAssignment{ID: candidates.Exact.ID, Source: ItemMatched}
	}
	for _, candidate := range candidates.Barcodes {
		if !candidate.Merged && !conflictingBrand(input.BrandKey, candidate.BrandKey) {
			if candidate.ID == current.ID {
				return current
			}
			return ItemAssignment{ID: candidate.ID, Source: ItemMatched}
		}
	}
	if current.Source == ItemCreated && input.PreviousSelection == 0 && input.MatchKey == "" {
		return current
	}
	codes := slices.DeleteFunc(slices.Clone(input.Content.Barcodes), func(code string) bool {
		return slices.ContainsFunc(candidates.Barcodes, func(c ItemCandidate) bool { return c.Barcode == code })
	})
	return ItemAssignment{Source: ItemCreated, MatchKey: input.MatchKey, Barcodes: codes}
}

func conflictingBrand(left, right string) bool {
	return left != "" && right != "" && left != right
}

// ValidItemImage проверяет адрес изображения, доступного редактору другого магазина.
func ValidItemImage(value string) bool {
	if len(value) > 2048 {
		return false
	}
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}
