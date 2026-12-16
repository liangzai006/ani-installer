{{/*
Expand the name of the chart.
*/}}
{{- define "dl-device-plugin.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "dl-device-plugin.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "dl-device-plugin.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "dl-device-plugin.labels" -}}
helm.sh/chart: {{ include "dl-device-plugin.chart" . }}
{{ include "dl-device-plugin.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "dl-device-plugin.selectorLabels" -}}
app.kubernetes.io/name: {{ include "dl-device-plugin.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app: dl-device-plugin
{{- if .Values.devicePlugin.selectorLabelsOverride }}
{{ toYaml .Values.devicePlugin.selectorLabelsOverride }}
{{- end }}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "dl-device-plugin.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "dl-device-plugin.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.devicePlugin.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Full image name with tag
*/}}
{{- define "dl-device-plugin.fullimagename" -}}
{{- $tag := printf "v%s" .Chart.AppVersion }}
{{- include "ani-common.registryImage" (dict "root" . "image" .Values.devicePlugin.image.repository) -}}:{{- .Values.devicePlugin.image.tag | default $tag -}}
{{- end }}

{{/*
Image registry secret name
*/}}
{{- define "dl-device-plugin.scheduler.imagePullSecrets" -}}
imagePullSecrets: {{ toYaml .Values.scheduler.imagePullSecrets | nindent 2 }}
{{- end }}
