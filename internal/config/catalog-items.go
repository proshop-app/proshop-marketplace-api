package config

import (
	"net/url"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

// LoadCatalogItems читает настройки пакетного заполнения без секретов HTTP и Kafka.
func LoadCatalogItems(env func(string) (string, bool)) (Config, error) {
	r := reader{env: env}
	cfg := Config{Database: r.database(), Images: r.imageStorageOrigin(), LogLevel: "info"}
	return cfg, r.err()
}

func (r *reader) imageStorageOrigin() catalog.ImageStorageOrigin {
	const key = "MARKETPLACE_IMAGE_STORAGE_ORIGIN"
	raw := strings.TrimSuffix(r.required(key), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || raw != "https://"+u.Host {
		r.fail(key, "ожидается HTTPS origin публичного бакета без пути")
	}
	return catalog.ImageStorageOrigin(raw)
}
