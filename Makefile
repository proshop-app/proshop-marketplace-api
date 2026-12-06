# Все команды — из корня. Инструменты не ставятся глобально: golangci-lint и
# air запускаются через go run с закреплёнными версиями, goose встроен в
# cmd/migrate и закреплён в go.mod. Новее go1.23.2 toolchain не нужен.
SHELL := /bin/bash

export GOTOOLCHAIN := local

GOLANGCI_LINT_VERSION := v2.3.1
AIR_VERSION           := v1.61.7
DEADCODE_VERSION      := v0.33.0
GITLEAKS_VERSION      := v8.27.2
GOVULNCHECK_VERSION   := v1.1.4

GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
AIR           := go run github.com/air-verse/air@$(AIR_VERSION)
DEADCODE      := go run golang.org/x/tools/cmd/deadcode@$(DEADCODE_VERSION)
GITLEAKS      := go run github.com/zricethezav/gitleaks/v8@$(GITLEAKS_VERSION)
GOVULNCHECK   := go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

# Окружение разработки указывает на docker-compose.yml. В кластере те же
# переменные задаёт выкат; любую можно переопределить: make dev HTTP_ADDR=:9000
DATABASE_URL        ?= postgres://marketplace:marketplace@localhost:25432/marketplace?sslmode=disable
KAFKA_BROKERS       ?= localhost:29094
KAFKA_TOPIC_PREFIX  ?=
OPERATOR_TOKEN      ?= local-operator-token-0123456789abcdef
HTTP_ADDR           ?= 127.0.0.1:8080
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
UNO_REFERENCE_DATA_DIR ?= $(or $(wildcard ../uno-reference-data),$(wildcard $(HOME)/Desktop/projects/uno-reference-data),../uno-reference-data)
SEARCH_DEV_DIR ?= $(or $(wildcard ../proshop-search),$(wildcard $(HOME)/Desktop/GolandProjects/proshop-search),../proshop-search)
TAXONOMY_BUNDLE ?=
TAXONOMY_REFERENCE_DIR ?= $(UNO_REFERENCE_DATA_DIR)/taxonomy/reference

DEV_ENV_KEYS := IDENTITY_HUB_URL IDENTITY_CLIENT_ID IDENTITY_BACKEND_SECRET IDENTITY_REFRESH_KEY \
    MARKETPLACE_PUBLIC_URL MARKETPLACE_IMAGE_STORAGE_ORIGIN PROMOTION_TIMEZONE DEV_SEARCH_BOOTSTRAP
dev: export DEV_ENV_KEYS := $(DEV_ENV_KEYS)
dev: export SEARCH_DEV_DIR := $(abspath $(SEARCH_DEV_DIR))

.PHONY: dev infra-up infra-down migrate reindex test test-integration lint deadcode build image verify
.PHONY: taxonomy-artifact taxonomy-check taxonomy-apply taxonomy-rollback taxonomy-image

## dev: инфраструктура, миграции, словари, таксономия и сервис с перезапуском при правках
dev: taxonomy-artifact infra-up
	$(MAKE) migrate
	$(MAKE) dev-reference
# Только dev подтверждает замену дерева: это одноразовая среда разработки.
	go run ./cmd/taxonomy apply --confirm-category-replacement
	while IFS= read -r line; do key=$${line%%=*}; value=$${line#*=}; \
	    case " $$DEV_ENV_KEYS " in *" $$key "*) export "$$key=$${!key:-$$value}" ;; esac; \
	done < .env.example; \
	exec bash scripts/dev.sh $(AIR) -c .air.toml

# Последний импорт атомарен. Когда он уже выполнен, ранние поставки
# нельзя запускать снова: часть их словарей уже на новой версии.
.PHONY: dev-reference
dev-reference:
	@imported=$$(docker compose exec -T postgres psql -U marketplace -d marketplace -At -v ON_ERROR_STOP=1 \
	    -c "SELECT EXISTS (SELECT 1 FROM reference.deliveries WHERE dictionary_code = 'abrasive_grit' AND version = 17 AND rolled_back_at IS NULL)") || exit $$?; \
	if [[ "$$imported" != t ]]; then \
	    $(MAKE) reference-bootstrap && \
	    $(MAKE) reference-apply && \
	    go run ./cmd/marketplace reference import --file "$(TAXONOMY_REFERENCE_DIR)/size-markings-v2.json" && \
	    python3 scripts/stage-dev-reference.py "$(TAXONOMY_REFERENCE_DIR)/verticals-v17.json" tmp/verticals-dev.json && \
	    go run ./cmd/marketplace reference import --file tmp/verticals-dev.json; \
	fi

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

verify:
	@status=0; TIMEFORMAT='%3R с'; \
	check() { \
	    local name="$$1"; shift; \
	    printf '\n[%s]\n' "$$name"; \
	    if time "$$@"; then \
	        printf '[%s] OK\n' "$$name"; \
	    else \
	        printf '[%s] Ошибка (%s)\n' "$$name" "$$?" >&2; \
	        status=1; \
	    fi; \
	}; \
	check lint $(MAKE) lint; \
	check test $(MAKE) test; \
	check gitleaks bash scripts/verify-secrets.sh $(GITLEAKS); \
	check govulncheck $(GOVULNCHECK) -show verbose ./...; \
	exit "$$status"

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
