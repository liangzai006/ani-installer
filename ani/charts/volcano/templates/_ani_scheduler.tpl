{{- define "volcano.schedulerConfig" -}}
{{- $text := .Values.custom.scheduler_config_override | default (.Files.Get .Values.basic.scheduler_config_file) -}}
{{- $config := fromYaml $text -}}
{{- $tiers := $config.tiers | default (list (dict "plugins" (list))) -}}
{{- $found := false -}}
{{- range $tier := $tiers -}}
{{- range $plugin := $tier.plugins -}}
{{- if eq $plugin.name "deviceshare" -}}
{{- $args := $plugin.arguments | default dict -}}
{{- $_ := set $args "deviceshare.VGPUEnable" true -}}
{{- $_ := set $plugin "arguments" $args -}}
{{- $found = true -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if not $found -}}
{{- $tier := last $tiers -}}
{{- $_ := set $tier "plugins" (append ($tier.plugins | default list) (dict "name" "deviceshare" "arguments" (dict "deviceshare.VGPUEnable" true))) -}}
{{- end -}}
{{- $_ := set $config "tiers" $tiers -}}
{{- toYaml $config -}}
{{- end -}}
