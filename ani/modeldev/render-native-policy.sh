#!/usr/bin/env bash
set -euo pipefail
source "${1:?parameters.sh}"
input=${2:?native-policy-input.json}
output=${3:?output.json}
[[ -f $input && ! -L $input && ! -L $output ]] || { echo 'Native policy inputs or output are invalid' >&2; exit 1; }
umask 077
tmp=$(mktemp "$ANI_WORK_DIR/native-policy.XXXXXXXX")
trap 'rm -f -- "$tmp"' EXIT
jq -e -n --slurpfile input "$input" --slurpfile sentinel "$ANI_WORK_DIR/native-policy-template-input.json" --slurpfile template "$ANI_WORK_DIR/native-policy-template.json" -f "$ANI_WORK_DIR/render-native-policy.jq" > "$tmp"
mv -f -- "$tmp" "$output"
