{{- define "ani-accelerator.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "ani-accelerator.fullname" -}}
{{- default (printf "%s-%s" .Release.Name (include "ani-accelerator.name" .)) .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "ani-accelerator.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | quote }}
app.kubernetes.io/name: {{ include "ani-accelerator.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "ani-accelerator.selectorLabels" -}}
app.kubernetes.io/name: {{ include "ani-accelerator.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: accelerator
{{- end -}}

{{- define "ani-accelerator.image" -}}
{{- $repository := required "image repository is required" .repository -}}
{{- if .digest -}}
{{- if not (regexMatch "^sha256:[a-f0-9]{64}$" .digest) -}}
{{- fail "image digest must contain 64 lowercase SHA256 hex characters" -}}
{{- end -}}
{{- printf "%s@%s" $repository .digest -}}
{{- else -}}
{{- $tag := required "an explicit image tag or digest is required" .tag -}}
{{- if eq $tag "latest" -}}{{- fail "latest image tags are not permitted" -}}{{- end -}}
{{- printf "%s:%s" $repository $tag -}}
{{- end -}}
{{- end -}}

{{- define "ani-accelerator.validate" -}}
{{- if eq .Values.database.runtimeSecret .Values.database.migrationSecret -}}
{{- fail "runtime and migration owner credentials must use separate Secrets" -}}
{{- end -}}
{{- if eq (int .Values.service.grpcPort) (int .Values.service.adminPort) -}}
{{- fail "gRPC and admin ports must differ" -}}
{{- end -}}
{{- if ge (int .Values.accelerator.collectIntervalSeconds) (int .Values.accelerator.freshnessSeconds) -}}
{{- fail "collectIntervalSeconds must be shorter than freshnessSeconds" -}}
{{- end -}}
{{- end -}}

{{- define "ani-accelerator.podSecurityContext" -}}
runAsNonRoot: true
runAsUser: 65532
runAsGroup: 65532
fsGroup: 65532
seccompProfile:
  type: RuntimeDefault
{{- end -}}

{{- define "ani-accelerator.securityContext" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities:
  drop: [ALL]
{{- end -}}
