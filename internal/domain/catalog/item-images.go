package catalog

import (
	"net/url"
	"slices"
	"strings"
	"unicode"
)

// ImageStorageOrigin — публичный HTTPS origin бакета платформы.
type ImageStorageOrigin string

// ItemGallery хранит адреса оригиналов в порядке показа и главное фото для строки подсказки.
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

// Gallery раскрывает ключи создателя в адреса оригиналов. Главная фотография идёт первой.
func (origin ImageStorageOrigin) Gallery(image string, assets []string) ItemGallery {
	images := make([]string, 0, len(assets)+1)
	for _, value := range append([]string{image}, assets...) {
		if address := origin.imageURL(value); address != "" && !slices.Contains(images, address) {
			images = append(images, address)
		}
	}
	return NewItemGallery(images)
}

func (origin ImageStorageOrigin) imageURL(value string) string {
	key, isURL := strings.CutPrefix(value, "/images/")
	if !isURL {
		key, isURL = strings.CutPrefix(value, string(origin)+"/")
	}
	if isURL {
		if strings.ContainsAny(key, "?#") {
			return ""
		}
		decoded, err := url.PathUnescape(key)
		if err != nil {
			return ""
		}
		key = decoded
	} else {
		key = strings.TrimPrefix(value, "images/")
	}
	segments := strings.Split(key, "/")
	if len(segments) < 3 || strings.Contains(segments[0], ":") || strings.Contains(key, "\\") ||
		strings.ContainsFunc(key, unicode.IsControl) {
		return ""
	}
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return ""
		}
	}
	path := url.URL{Path: "/" + key}
	address := string(origin) + path.EscapedPath()
	if !ValidItemImage(address) {
		return ""
	}
	return address
}
