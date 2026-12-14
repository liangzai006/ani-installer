{{- define "ani-governance.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end }}
{{- define "ani-governance.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else if contains (include "ani-governance.name" .) .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name (include "ani-governance.name" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end }}
{{- define "ani-governance.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | quote }}
app.kubernetes.io/name: {{ include "ani-governance.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}
{{- define "ani-governance.selectorLabels" -}}
app.kubernetes.io/name: {{ include "ani-governance.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: server
{{- end }}
{{- define "ani-governance.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "ani-governance.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end }}
{{- define "ani-governance.image" -}}
{{- if .digest -}}
{{- printf "%s@%s" .repository .digest -}}
{{- else -}}
{{- printf "%s:%s" .repository (required "image tag or digest is required" .tag) -}}
{{- end -}}
{{- end }}

{{/* Gov starts its quota listener for the owners it connects to. */}}
{{- define "ani-governance.quotaEnabled" -}}
{{- if or .Values.downstream.resource.enabled .Values.downstream.modeldev.enabled .Values.downstream.inference.enabled -}}true{{- end -}}
{{- end -}}

{{- define "ani-governance.rpcDiscoveryEnabled" -}}
{{- if or (include "ani-governance.quotaEnabled" .) (and .Values.downstream.observability.enabled (hasPrefix "discovery:" .Values.downstream.observability.address)) (and .Values.downstream.accelerator.enabled (hasPrefix "discovery:" .Values.downstream.accelerator.address)) -}}true{{- end -}}
{{- end -}}

{{- define "ani-governance.runtimeEnv" -}}
- name: HOSTNAME
  valueFrom:
    fieldRef:
      fieldPath: metadata.name
- name: POD_UID
  valueFrom:
    fieldRef:
      fieldPath: metadata.uid
- name: POD_IP
  valueFrom:
    fieldRef:
      fieldPath: status.podIP
- name: POD_NAMESPACE
  valueFrom:
    fieldRef:
      fieldPath: metadata.namespace
- name: ANI_GOV_EVENT_NAMESPACE
  value: {{ default (printf "%s/%s" .Release.Namespace (include "ani-governance.fullname" .)) .Values.eventNamespace | quote }}
- name: ANI_INFERENCE_HOSTPATH_GRANTS
  value: {{ .Values.downstream.inference.hostPathGrants | toJson | quote }}
{{- if .Values.knowledgeBase.grpcAddress }}
- name: KB_SERVICE_GRPC_ADDR
  value: {{ .Values.knowledgeBase.grpcAddress | quote }}
- name: KB_SERVICE_GRPC_CA_FILE
  value: /service-identity/kb/ca.crt
- name: KB_SERVICE_GRPC_CERT_FILE
  value: /service-identity/kb/tls.crt
- name: KB_SERVICE_GRPC_KEY_FILE
  value: /service-identity/kb/tls.key
- name: KB_SERVICE_GRPC_SERVER_NAME
  value: {{ .Values.knowledgeBase.serverName | quote }}
{{- end }}
- name: GOWIND_CRYPTO_KEY
  valueFrom:
    secretKeyRef:
      name: {{ .Values.config.authSecret }}
      key: global-encryption-key
- name: ANI_ACCESS_KEY_ENCRYPTION_KEY_FILE
  value: /run/secrets/access-key-encryption-key
{{- if .Values.downstream.modeldev.enabled }}
- name: ANI_MODELDEV_ADDR
  value: {{ required "downstream.modeldev.address is required" .Values.downstream.modeldev.address | quote }}
- name: ANI_MODELDEV_CA
  value: /service-identity/modeldev/ca.crt
- name: ANI_MODELDEV_CERT
  value: /service-identity/modeldev/tls.crt
- name: ANI_MODELDEV_KEY
  value: /service-identity/modeldev/tls.key
{{- end }}
{{- if .Values.auth.consoleOrigins }}
- name: GWA_AUTH_CONSOLE_ORIGINS
  value: {{ join "," .Values.auth.consoleOrigins | quote }}
{{- end }}
{{- if .Values.auth.bossOrigins }}
- name: GWA_AUTH_BOSS_ORIGINS
  value: {{ join "," .Values.auth.bossOrigins | quote }}
{{- end }}
{{- if .Values.auth.insecureRefreshCookie }}
- name: GWA_AUTH_REFRESH_COOKIE_INSECURE
  value: "true"
{{- end }}
{{- if .Values.downstream.observability.enabled }}
- name: ANI_OBSERVABILITY_GRPC_ADDR
  value: {{ required "downstream.observability.address is required" .Values.downstream.observability.address | quote }}
- name: ANI_OBSERVABILITY_CA_FILE
  value: /service-identity/observability/ca.crt
- name: ANI_OBSERVABILITY_CLIENT_CERT_FILE
  value: /service-identity/observability/tls.crt
- name: ANI_OBSERVABILITY_CLIENT_KEY_FILE
  value: /service-identity/observability/tls.key
{{- end }}
{{- if .Values.downstream.sessionGateway.enabled }}
- name: ANI_INSTANCE_SG_ADDR
  value: {{ required "downstream.sessionGateway.address is required" .Values.downstream.sessionGateway.address | quote }}
- {name: ANI_INSTANCE_SG_SERVER_NAME, value: ani-session-gateway}
- {name: ANI_INSTANCE_SG_CA_FILE, value: /service-identity/session/ca.crt}
- {name: ANI_INSTANCE_SG_CERT_FILE, value: /service-identity/session/tls.crt}
- {name: ANI_INSTANCE_SG_KEY_FILE, value: /service-identity/session/tls.key}
{{- end }}
{{- if .Values.downstream.resource.enabled }}
- name: ANI_INSTANCE_ADDR
  value: {{ required "downstream.resource.address is required" .Values.downstream.resource.address | quote }}
- name: ANI_INSTANCE_CLUSTER_ID
  value: {{ required "downstream.resource.clusterID is required" .Values.downstream.resource.clusterID | quote }}
- name: ANI_INSTANCE_CA
  value: /service-identity/resource/ca.crt
- name: ANI_INSTANCE_CERT
  value: /service-identity/resource/tls.crt
- name: ANI_INSTANCE_KEY
  value: /service-identity/resource/tls.key
{{- if .Values.downstream.resource.networkEnabled }}
- name: ANI_NETWORK_ADDR
  value: {{ required "downstream.resource.address is required" .Values.downstream.resource.address | quote }}
- name: ANI_NETWORK_CA
  value: /service-identity/resource/ca.crt
- name: ANI_NETWORK_CERT
  value: /service-identity/resource/tls.crt
- name: ANI_NETWORK_KEY
  value: /service-identity/resource/tls.key
{{- end }}
{{- if .Values.downstream.resource.imageEnabled }}
- name: ANI_IMAGE_ADDR
  value: {{ required "downstream.resource.address is required" .Values.downstream.resource.address | quote }}
- name: ANI_IMAGE_CA
  value: /service-identity/resource/ca.crt
- name: ANI_IMAGE_CERT
  value: /service-identity/resource/tls.crt
- name: ANI_IMAGE_KEY
  value: /service-identity/resource/tls.key
{{- end }}
{{- end }}
{{- if .Values.downstream.model.enabled }}
- name: ANI_MODEL_ADDR
  value: {{ required "downstream.model.address is required" .Values.downstream.model.address | quote }}
- name: ANI_MODEL_SERVER_NAME
  value: {{ required "downstream.model.serverName is required" .Values.downstream.model.serverName | quote }}
- name: ANI_MODEL_CA
  value: /service-identity/model/ca.crt
- name: ANI_MODEL_CERT
  value: /service-identity/model/tls.crt
- name: ANI_MODEL_KEY
  value: /service-identity/model/tls.key
{{- end }}
{{- if .Values.downstream.inference.enabled }}
- name: ANI_INFERENCE_PROMETHEUS_URL
  value: {{ .Values.downstream.inference.prometheusURL | default .Values.platformComponents.prometheusURL | quote }}
- name: ANI_INFERENCE_RUNTIME_NAMESPACE
  value: {{ .Values.downstream.inference.runtimeNamespace | quote }}
- name: ANI_INFERENCE_INVOCATION_ENDPOINT
  value: {{ .Values.downstream.inference.invocationEndpoint | quote }}
- name: ANI_INFERENCE_ADDR
  value: {{ required "downstream.inference.address is required" .Values.downstream.inference.address | quote }}
- name: ANI_INFERENCE_SERVER_NAME
  value: {{ required "downstream.inference.serverName is required" .Values.downstream.inference.serverName | quote }}
- name: ANI_INFERENCE_CA_FILE
  value: /service-identity/inference/ca.crt
- name: ANI_INFERENCE_CERT_FILE
  value: /service-identity/inference/tls.crt
- name: ANI_INFERENCE_KEY_FILE
  value: /service-identity/inference/tls.key
{{- end }}
{{- if .Values.downstream.accelerator.enabled }}
- name: ANI_ACCELERATOR_CONNECTION_REF
  value: {{ .Values.downstream.accelerator.connectionRef | quote }}
- name: ANI_ACCELERATOR_ADDR
  value: {{ required "downstream.accelerator.address is required" .Values.downstream.accelerator.address | quote }}
- name: ANI_ACCELERATOR_SERVER_NAME
  value: {{ required "downstream.accelerator.serverName is required" .Values.downstream.accelerator.serverName | quote }}
- name: ANI_ACCELERATOR_CA
  value: /service-identity/accelerator/ca.crt
- name: ANI_ACCELERATOR_CERT
  value: /service-identity/accelerator/tls.crt
- name: ANI_ACCELERATOR_KEY
  value: /service-identity/accelerator/tls.key
{{- end }}
{{- if .Values.platformComponents.prometheusURL }}
- name: ANI_PLATFORM_COMPONENTS_PROMETHEUS_URL
  value: {{ .Values.platformComponents.prometheusURL | quote }}
{{- end }}
{{- if .Values.componentLogStream.enabled }}
- name: ANI_COMPONENT_LOG_STREAM_CONFIG
  value: {{ .Values.componentLogStream.configPath | quote }}
{{- end }}
{{- if include "ani-governance.quotaEnabled" . }}
- name: ANI_QUOTA_INTERNAL_ADDR
  value: {{ printf ":%d" (int .Values.quotaInternal.port) | quote }}
- name: ANI_QUOTA_CA_FILE
  value: /service-identity/quota/ca.crt
- name: ANI_QUOTA_CERT_FILE
  value: /service-identity/quota/tls.crt
- name: ANI_QUOTA_KEY_FILE
  value: /service-identity/quota/tls.key
{{- if .Values.downstream.resource.enabled }}
- name: ANI_QUOTA_RESOURCE_DNS_SAN
  value: {{ required "quotaInternal.resourceDNSSAN is required with downstream.resource" .Values.quotaInternal.resourceDNSSAN | quote }}
{{- end }}
{{- end }}
{{- end }}
