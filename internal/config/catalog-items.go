package config

// LoadCatalogItems читает настройки пакетного заполнения без секретов HTTP и Kafka.
func LoadCatalogItems(env func(string) (string, bool)) (Config, error) {
	r := reader{env: env}
	cfg := Config{Database: r.database(), LogLevel: "info"}
	return cfg, r.err()
}
