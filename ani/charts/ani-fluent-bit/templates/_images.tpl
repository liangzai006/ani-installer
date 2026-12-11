{{/* Resolve the site's Registry while keeping image names and versions in this Chart. */}}
{{- define "ani-fluent-bit.registryImage" -}}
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

{{- define "fluent-bit.image" -}}
{{- $tag := ternary "" (printf ":%s" (toString .tag)) (or (empty .tag) (eq "-" (toString .tag))) -}}
{{- $digest := ternary "" (printf "@%s" .digest) (empty .digest) -}}
{{- $global := dict "imageRegistry" (.registry | default "") "namespaceRewrite" .namespaceRewrite -}}
{{- include "ani-fluent-bit.registryImage" (dict "root" (dict "Values" (dict "global" $global)) "image" (printf "%s%s%s" .repository $tag $digest)) -}}
{{- end -}}
