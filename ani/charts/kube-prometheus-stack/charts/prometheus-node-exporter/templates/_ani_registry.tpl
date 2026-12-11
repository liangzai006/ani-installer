{{/* Resolve the site's Registry while keeping image names and versions in this Chart. */}}
{{- define "kube-prometheus-stack.registryImage" -}}
{{- $image := .image -}}
{{- $global := .root.Values.global | default dict -}}
{{- $registry := default $global.imageRegistry .registry | default "" -}}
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
{{- with $global.namespaceRewrite -}}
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
