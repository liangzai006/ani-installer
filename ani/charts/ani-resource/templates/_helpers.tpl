{{- define "ani-resource.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "ani-resource.fullname" -}}
{{- default (printf "%s-%s" .Release.Name (include "ani-resource.name" .)) .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "ani-resource.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | quote }}
app.kubernetes.io/name: {{ include "ani-resource.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "ani-resource.selectorLabels" -}}
app.kubernetes.io/name: {{ include "ani-resource.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: compute
{{- end -}}

{{- define "ani-resource.image" -}}
{{- $repository := required "image repository is required" .repository -}}
{{- if .digest -}}
{{- if not (regexMatch "^sha256:[a-f0-9]{64}$" .digest) -}}
{{- fail "image digest must be sha256 followed by 64 lowercase hex characters" -}}
{{- end -}}
{{- printf "%s@%s" $repository .digest -}}
{{- else -}}
{{- $tag := required "an explicit image tag or digest is required" .tag -}}
{{- if eq $tag "latest" -}}{{- fail "latest image tags are not permitted" -}}{{- end -}}
{{- printf "%s:%s" $repository $tag -}}
{{- end -}}
{{- end -}}

{{- define "ani-resource.validate" -}}
{{- $uuid := required "compute.clusterID is required" .Values.compute.clusterID -}}
{{- if or (not (regexMatch "^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$" $uuid)) (eq $uuid "00000000-0000-0000-0000-000000000000") -}}
{{- fail "compute.clusterID must be a canonical nonzero UUID" -}}
{{- end -}}
{{- if eq .Values.database.runtimeSecret .Values.database.migrationSecret -}}
{{- fail "runtime and migration credentials must use separate Secrets" -}}
{{- end -}}
{{- if not (regexMatch "^[a-z_][a-z0-9_]{0,62}$" .Values.database.runtimeRole) -}}
{{- fail "database.runtimeRole must be a lowercase PostgreSQL role name" -}}
{{- end -}}
{{- if eq (int .Values.service.grpcPort) (int .Values.service.adminPort) -}}
{{- fail "gRPC and admin ports must differ" -}}
{{- end -}}
{{- if and .Values.governance.enabled (or .Values.governance.instanceEnabled .Values.governance.vmEnabled) (or (eq (int .Values.governance.terminalPort) (int .Values.service.grpcPort)) (eq (int .Values.governance.terminalPort) (int .Values.service.adminPort))) -}}
{{- fail "terminal, gRPC and admin ports must differ" -}}
{{- end -}}
{{- if and .Values.imageRuntime.enabled (not .Values.governance.enabled) -}}
{{- fail "image runtime requires the Resource governance composition" -}}
{{- end -}}
{{- if and .Values.imageRuntime.enabled (or (lt (int .Values.imageRuntime.port) 1) (gt (int .Values.imageRuntime.port) 65535) (eq (int .Values.imageRuntime.port) (int .Values.service.grpcPort)) (eq (int .Values.imageRuntime.port) (int .Values.service.adminPort)) (and (or .Values.governance.instanceEnabled .Values.governance.vmEnabled) (eq (int .Values.imageRuntime.port) (int .Values.governance.terminalPort)))) -}}
{{- fail "image runtime needs a distinct valid port" -}}
{{- end -}}
{{- end -}}

{{- define "ani-resource.podSecurityContext" -}}
runAsNonRoot: true
runAsUser: 65532
runAsGroup: 65532
fsGroup: 65532
seccompProfile:
  type: RuntimeDefault
{{- end -}}

{{- define "ani-resource.securityContext" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities:
  drop: [ALL]
{{- end -}}

{{- define "ani-resource.computeConfig" -}}
{{- dict "DatabaseDSNFile" "/run/ani-resource/database.dsn" "ClusterID" .Values.compute.clusterID | toJson -}}
{{- end -}}
