#!/usr/bin/env bash
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
head=$(git rev-parse HEAD)
worktree=$(git status --porcelain)
dirty=0
if [[ -n "$worktree" ]]; then
    dirty=1
fi

make_command=$1
gitleaks_version=$2
govulncheck_version=$3
status=0
results=()

check() {
    local name=$1 code=0 started=$SECONDS duration
    shift

    printf '\n[%s]\n' "$name"
    "$@" || code=$?
    duration=$((SECONDS - started))
    results+=("$name $code ${duration}s")

    if (( code == 0 )); then
        printf '[%s] OK (%ds)\n' "$name" "$duration"
    else
        printf '[%s] Ошибка (%d, %ds)\n' "$name" "$code" "$duration" >&2
        status=1
    fi
}

check lint "$make_command" lint
check test "$make_command" test
check gitleaks bash scripts/verify-secrets.sh go run "github.com/zricethezav/gitleaks/v8@$gitleaks_version"
check govulncheck go run "golang.org/x/vuln/cmd/govulncheck@$govulncheck_version" -show verbose ./...

mkdir -p tmp
report=$(mktemp tmp/.verify-result.XXXXXX)
trap 'rm -f -- "$report"' EXIT
{
    printf 'head=%s\ndirty=%d\nfinished_at=%s\n' "$head" "$dirty" "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    printf '%s\n' "${results[@]}"
} > "$report"
mv -f -- "$report" .verify-result

exit "$status"
