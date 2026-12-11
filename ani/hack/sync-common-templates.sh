#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
source_file="$root/ani/hack/templates/_images.tpl"
mode=${1:-}

for chart in "$root"/ani/charts/ani-*; do
  target="$chart/templates/_images.tpl"
  [ -f "$target" ] || continue
  if [ "$mode" = "--check" ]; then
    if ! cmp -s "$source_file" "$target"; then
      printf '模板不一致: %s\n' "$target" >&2
      exit 1
    fi
  else
    cp "$source_file" "$target"
  fi
done

if [ "$mode" = "--check" ]; then
  printf '%s\n' '镜像模板一致'
fi
