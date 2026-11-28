# Все команды — из корня. Инструменты не ставятся глобально: golangci-lint и
# air запускаются через go run с закреплёнными версиями, goose встроен в
# cmd/migrate и закреплён в go.mod. Новее go1.23.2 toolchain не нужен.
SHELL := /bin/bash

export GOTOOLCHAIN := local

GOLANGCI_LINT_VERSION := v2.3.1
AIR_VERSION           := v1.61.7
DEADCODE_VERSION      := v0.33.0

GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
AIR           := go run github.com/air-verse/air@$(AIR_VERSION)
DEADCODE      := go run golang.org/x/tools/cmd/deadcode@$(DEADCODE_VERSION)

# Окружение разработки указывает на docker-compose.yml. В кластере те же
# переменные задаёт выкат; любую можно переопределить: make dev HTTP_ADDR=:9000
DATABASE_URL        ?= postgres://marketplace:marketplace@localhost:25432/marketplace?sslmode=disable
KAFKA_BROKERS       ?= localhost:29094
KAFKA_TOPIC_PREFIX  ?=
OPERATOR_TOKEN      ?= local-operator-token-0123456789abcdef
HTTP_ADDR           ?= :8080
REDIS_URL           ?= redis://localhost:26379/0
# внутренний API сервера Proshop (PORT из его .env.example) и служебный токен к нему
PLATFORM_API_URL          ?= http://localhost:5001
SERVICE_TOKEN_MARKETPLACE ?= local-marketplace-service-token-0123456789
# песочница входа по звонку: любой номер подтверждается сам, sms.ru не вызывается
SMSRU_MODE ?= sandbox
SEARCH_URL ?= http://localhost:5002
SEARCH_MARKETPLACE_TOKEN ?= local-marketplace-search-token-0123456789
export PROMOTION_EVENTS_PER_MINUTE PROMOTION_TICK_INTERVAL
export PROMOTION_TIMEZONE PROMOTION_SEARCH_RELEVANCE_DEPTH SERVER_API_TOKEN
export DATABASE_URL KAFKA_BROKERS KAFKA_TOPIC_PREFIX OPERATOR_TOKEN HTTP_ADDR
export REDIS_URL PLATFORM_API_URL SERVICE_TOKEN_MARKETPLACE SMSRU_MODE SEARCH_URL SEARCH_MARKETPLACE_TOKEN

IMAGE ?= proshop-marketplace:dev
TAXONOMY_IMAGE ?= proshop-marketplace-taxonomy:dev
UNO_REFERENCE_DATA_DIR ?= ../uno-reference-data
TAXONOMY_BUNDLE ?=

.PHONY: dev infra-up infra-down migrate reindex test test-integration lint deadcode build image
.PHONY: taxonomy-artifact taxonomy-check taxonomy-apply taxonomy-rollback taxonomy-image

## dev: инфраструктура, миграции, словари, таксономия и сервис с перезапуском при правках
dev: taxonomy-artifact infra-up
	$(MAKE) migrate
	$(MAKE) reference-bootstrap
	$(MAKE) reference-apply
# Только dev подтверждает замену дерева: это одноразовая среда разработки.
	go run ./cmd/taxonomy apply --confirm-category-replacement
	$(AIR) -c .air.toml

## infra-up: PostgreSQL, OpenSearch, Kafka (KRaft) и Redis, ждать готовности
infra-up:
	docker compose up -d --wait

## infra-down: остановить инфраструктуру, данные остаются в томах
infra-down:
	docker compose down

## migrate: применить миграции к DATABASE_URL
migrate:
	go run ./cmd/migrate up

## reindex: перестроить индекс предложений из проекции
reindex:
	go run ./cmd/marketplace reindex

## test: юнит-тесты домена, приложения, транспорта и сторож слоистости
test: taxonomy-artifact
	go test -race -count=1 ./...

## test-integration: интеграционные тесты инфраструктуры на compose
test-integration: taxonomy-artifact infra-up
	UNO_REFERENCE_DATA_DIR="$(abspath $(UNO_REFERENCE_DATA_DIR))" \
		go test -race -count=1 -timeout 30m -tags integration ./internal/infrastructure/...

## lint: golangci-lint с depguard по слоям
lint: deadcode
	$(GOLANGCI_LINT) run ./...

## deadcode: недостижимые функции в fake, портах и хранилищах сессий
deadcode: taxonomy-artifact
	@result="$$( $(DEADCODE) -test -tags integration \
		-filter '/internal/(application/(fake|ports)|domain/(buyer|operator)|infrastructure/redis)$$' ./... )" \
		|| exit $$?; \
	if [[ -n "$$result" ]]; then printf '%s\n' "$$result"; exit 1; fi

## build: бинарники сервиса, миграций и загрузчика таксономии в bin/
build: taxonomy-artifact
	CGO_ENABLED=0 go build -trimpath -o bin/marketplace ./cmd/marketplace
	CGO_ENABLED=0 go build -trimpath -o bin/migrate ./cmd/migrate
	CGO_ENABLED=0 go build -trimpath -o bin/taxonomy ./cmd/taxonomy
	CGO_ENABLED=0 go build -trimpath -o bin/geoip-update ./cmd/geoip

## image: образ сервиса
image: taxonomy-artifact
	docker build -t $(IMAGE) .

## taxonomy-artifact: проверить локальный артефакт и подготовить его для go:embed
taxonomy-artifact:
	python3 scripts/stage-taxonomy.py "$(or $(TAXONOMY_BUNDLE),$(UNO_REFERENCE_DATA_DIR))"

## taxonomy-check: проверить встроенную поставку без базы и внешних сервисов
taxonomy-check: taxonomy-artifact
	go run ./cmd/taxonomy check

## taxonomy-apply: идемпотентно установить готовую поставку после миграций
# Вне dev оператор должен явно подтвердить замену: существующие товары могут требовать переназначения.
taxonomy-apply: taxonomy-artifact
	go run ./cmd/taxonomy apply

## taxonomy-rollback: восстановить предыдущее содержимое новой версией
taxonomy-rollback: taxonomy-artifact
	go run ./cmd/taxonomy rollback

## taxonomy-image: собрать готовый образ с данными каталога
taxonomy-image: taxonomy-artifact
	docker build --target taxonomy -t $(TAXONOMY_IMAGE) .

.PHONY: reference-apply
reference-apply:
	go run ./cmd/marketplace reference apply-all --dir deploy/reference

.PHONY: reference-bootstrap
## reference-bootstrap: зарегистрировать недостающие словари для встроенной таксономии
reference-bootstrap:
	go run ./cmd/marketplace reference import --file deploy/reference/bootstrap.json
