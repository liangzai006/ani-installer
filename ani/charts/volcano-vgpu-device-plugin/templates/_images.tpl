{{/* Resolve the site's Registry while keeping image names and versions in this Chart. */}}
{{- define "volcano-vgpu-device-plugin.registryImage" -}}
{{- $image := .image -}}
{{- $registry := default .root.Values.global.imageRegistry .registry | default "" -}}
{{- if $registry -}}
{{- $parts := splitList "/" $image -}}
{{- $first := first $parts -}}
{{- if and (gt (len $parts) 1) (or (contains "." $first) (contains ":" $first) (eq $first "localhost")) -}}
{{- $parts = rest $parts -}}
{{- end -}}
{{- if eq (len $parts) 1 -}}
{{- $parts = list "library" (first $parts) -}}
{{- end -}}
{{- $namespace := join "/" (initial $parts) -}}
{{- $leaf := last $parts -}}
{{- with .root.Values.global.namespaceRewrite -}}
{{- if eq .policy "changePrefix" -}}
{{- $match := "" -}}
{{- range .src -}}{{- if contains . $namespace -}}{{- $match = . -}}{{- end -}}{{- end -}}
{{- if $match -}}{{- $namespace = replace $match .dest $namespace -}}{{- else -}}{{- $namespace = printf "%s/%s" .dest $namespace -}}{{- end -}}
{{- end -}}
{{- end -}}
{{- $image = printf "%s/%s/%s" $registry $namespace $leaf -}}
{{- end -}}
{{- $image -}}
{{- end -}}
