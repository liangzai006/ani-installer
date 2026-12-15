{{- define "fluent-bit.image" -}}
{{- $tag := ternary "" (printf ":%s" (toString .tag)) (or (empty .tag) (eq "-" (toString .tag))) -}}
{{- $digest := ternary "" (printf "@%s" .digest) (empty .digest) -}}
{{- $global := dict "imageRegistry" (.registry | default "") "namespaceRewrite" .namespaceRewrite -}}
{{- include "ani-common.registryImage" (dict "root" (dict "Values" (dict "global" $global)) "image" (printf "%s%s%s" .repository $tag $digest)) -}}
{{- end -}}
