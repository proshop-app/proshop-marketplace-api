#!/usr/bin/env bash
set -euo pipefail

if [[ "$DEV_SEARCH_BOOTSTRAP" != true ]]; then
    exec "$@"
fi

if [[ ! "$SEARCH_URL" =~ ^http://(localhost|127\.0\.0\.1):[0-9]+$ ]]; then
    echo 'DEV_SEARCH_BOOTSTRAP требует локальный proshop-search' >&2
    exit 1
fi

search_ready() {
    curl -fsS --max-time 2 "$SEARCH_URL/health/ready" >/dev/null 2>&1
}

if ! search_ready; then
    if [[ ! -f "$SEARCH_DEV_DIR/Makefile" ]]; then
        echo 'Укажите SEARCH_DEV_DIR с локальным checkout proshop-search' >&2
        exit 1
    fi

    # Отдельная группа позволяет завершить только запущенный нами Search вместе с Air.
    set -m
    (
        # У поиска свои брокер, настройки входа и версия Go из go.mod.
        unset MAKEFLAGS IDENTITY_HUB_URL KAFKA_BROKERS KAFKA_TOPIC_PREFIX REFERENCE_READ_TOKEN
        export COMPOSE_PROJECT_NAME="${COMPOSE_PROJECT_NAME:-proshop-marketplace}-search"
        export SERVER_PORT="${SEARCH_URL##*:}"
        export GOTOOLCHAIN=auto

        exec make -C "$SEARCH_DEV_DIR" dev
    ) &
    search_pid=$!
    set +m
    trap 'kill -TERM -- "-$search_pid" 2>/dev/null || true; wait "$search_pid" 2>/dev/null || true' EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM

    deadline=$((SECONDS + 240))
    until search_ready; do
        if ! kill -0 "$search_pid" 2>/dev/null || (( SECONDS >= deadline )); then
            echo 'Не дождались готовности локального proshop-search' >&2
            exit 1
        fi

        sleep 1
    done
fi

go run ./cmd/marketplace reindex --if-missing
if [[ -z "${search_pid:-}" ]]; then
    exec "$@"
fi

"$@"
