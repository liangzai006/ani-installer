{{- define "ani-observability.logProfile" -}}
{{- $profile := .Files.Get "files/source-profile.json" | fromJson -}}
{{- range $group := $profile.timestamp_groups -}}
{{- $_ := set $group "index_patterns" (list (printf "%s*" $.Values.logs.indexPrefix)) -}}
{{- end -}}
{{- $profile | toJson -}}
{{- end -}}
