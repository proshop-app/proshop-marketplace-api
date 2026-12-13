package catalog

import (
	"slices"
	"strings"
	"unicode"
)

const (
	// maxItemImageBytes ограничивает ключ фото тем же пределом, что и сервер магазина.
	maxItemImageBytes = 2048
	// itemImageSection — раздел оригиналов товаров в ключе `<магазин>/products/…`.
	itemImageSection = "products"
)

// ItemGallery хранит ключи оригиналов в порядке показа и главное фото для строки подсказки.
// Адрес бакета сюда не попадает: фронт берёт картинку через `/images/<ключ>` своего хоста,
// сервер магазина копирует её из хранилища по ключу.
type ItemGallery struct {
	ImageURL *string  `json:"imageUrl"`
	Images   []string `json:"images"`
}

// NewItemGallery назначает первую фотографию главной.
func NewItemGallery(images []string) ItemGallery {
	gallery := ItemGallery{Images: images}
	if len(images) > 0 {
		gallery.ImageURL = &images[0]
	}
	return gallery
}

// CardGallery собирает галерею из ключей карточки создателя. Главная фотография идёт первой;
// адреса и прочие значения, не являющиеся ключом оригинала товара, отбрасываются.
func CardGallery(image string, assets []string) ItemGallery {
	images := make([]string, 0, len(assets)+1)
	for _, value := range append([]string{image}, assets...) {
		if ValidItemImage(value) && !slices.Contains(images, value) {
			images = append(images, value)
		}
	}
	return NewItemGallery(images)
}

// ValidItemImage проверяет ключ оригинала товара `<магазин>/products/…`: не адрес, не путь
// `/images/…` и не размерный вариант `…@md.webp` — тот же договор, что у сервера магазина.
func ValidItemImage(value string) bool {
	if value == "" || len(value) > maxItemImageBytes || strings.ContainsRune(value, '\\') ||
		strings.ContainsFunc(value, unicode.IsControl) || strings.ContainsFunc(value, unicode.IsSpace) {
		return false
	}
	segments := strings.Split(value, "/")
	if len(segments) < 3 || strings.Contains(segments[0], ":") || segments[1] != itemImageSection ||
		strings.Contains(segments[len(segments)-1], "@") {
		return false
	}
	return !slices.ContainsFunc(segments, func(segment string) bool {
		return segment == "" || segment == "." || segment == ".."
	})
}
