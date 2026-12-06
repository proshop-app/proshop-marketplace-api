#!/usr/bin/env bash
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
config="$PWD/.gitleaks.toml"
base=$(git rev-parse --verify refs/remotes/origin/master^{commit})
git merge-base "$base" HEAD >/dev/null

scan_dir=$(mktemp -d)
trap 'rm -rf -- "$scan_dir"' EXIT
mkdir "$scan_dir/tree"

# Снимок содержит текущие версии отслеживаемых и новых неигнорируемых файлов.
git ls-files --cached --others --exclude-standard --deduplicate -z |
    while IFS= read -r -d '' file; do
        if [[ -f "$file" && ! -L "$file" ]]; then
            target="$scan_dir/tree/$file"
            mkdir -p "${target%/*}"
            cp -- "$file" "$target"
        fi
    done

cat > "$scan_dir/report.tmpl" <<'TEMPLATE'
{{range .}}{{printf "%q:%d %s\n" .File .StartLine .RuleID}}{{end}}
TEMPLATE

status=0
printf '%s\n' 'Gitleaks — рабочее дерево'
(
    cd "$scan_dir/tree"
    "$@" dir --config "$config" --redact=100 --ignore-gitleaks-allow --no-banner \
        --report-format template --report-template "$scan_dir/report.tmpl" --report-path - .
) || status=1

printf '%s\n' 'Gitleaks — история ветки'
"$@" git --config "$config" --redact=100 --ignore-gitleaks-allow --no-banner \
    --report-format template --report-template "$scan_dir/report.tmpl" --report-path - \
    --log-opts="--diff-merges=first-parent $base..HEAD" . || status=1

exit "$status"
