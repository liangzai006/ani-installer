{{- define "ani-kb.fullname" -}}ani-kb{{- end -}}
{{- define "ani-kb.image" -}}{{ printf "%s:%s" .repository .tag }}{{- end -}}
