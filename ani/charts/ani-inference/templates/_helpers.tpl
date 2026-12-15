{{/* The release name is the resource prefix so installs are predictable. */}}
{{- define "ani-inference.name" -}}
{{- default "ani-inference" .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "ani-inference.fullname" -}}
{{- default .Release.Name .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "ani-inference.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "ani-inference.labels" -}}
helm.sh/chart: {{ include "ani-inference.chart" . }}
app.kubernetes.io/name: {{ include "ani-inference.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "ani-inference.selectorLabels" -}}
app.kubernetes.io/name: {{ include "ani-inference.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "ani-inference.migrationLabels" -}}
helm.sh/chart: {{ include "ani-inference.chart" . }}
app.kubernetes.io/name: {{ printf "%s-migration" (include "ani-inference.name" .) }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/component: migration
{{- end -}}

{{- define "ani-inference.serviceAccountName" -}}
{{- default (include "ani-inference.fullname" .) .Values.serviceAccount.name -}}
{{- end -}}

{{- define "ani-inference.runtimeServiceAccountName" -}}
{{- default (printf "%s-runtime" (include "ani-inference.fullname" .)) .Values.runtimeServiceAccount.name -}}
{{- end -}}

{{- define "ani-inference.image" -}}
{{- include "ani-inference.imageReference" (dict "image" .Values.image "field" "image") -}}
{{- end -}}

{{- define "ani-inference.migrationImage" -}}
{{- include "ani-inference.imageReference" (dict "image" .Values.migration.image "field" "migration.image") -}}
{{- end -}}

{{- define "ani-inference.gatewayAuthzImage" -}}
{{- include "ani-inference.imageReference" (dict "image" .Values.gatewayAuthz.image "field" "gatewayAuthz.image") -}}
{{- end -}}

{{- define "ani-inference.imageReference" -}}
{{- $repository := required (printf "%s.repository is required" .field) (trim (default "" .image.repository)) -}}
{{- $digest := trim (default "" .image.digest) -}}
{{- if $digest -}}
{{- if not (regexMatch "^sha256:[a-f0-9]{64}$" $digest) -}}
{{- fail (printf "%s.digest must be sha256 followed by 64 lowercase hexadecimal characters" .field) -}}
{{- end -}}
{{- printf "%s@%s" $repository $digest -}}
{{- else -}}
{{- printf "%s:%s" $repository (required (printf "%s.tag is required when digest is empty" .field) (trim (default "" .image.tag))) -}}
{{- end -}}
{{- end -}}

{{- define "ani-inference.gatewayAuthzServiceName" -}}
{{- printf "%s-authz" (include "ani-inference.fullname" .) -}}
{{- end -}}

{{- define "ani-inference.higressRoleName" -}}
{{- printf "%s-%s-higress-rate-limit" (include "ani-inference.fullname" .) .Release.Namespace | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* The same runtime rules are bound only within an actual tenant. */}}
{{- define "ani-inference.runtimeRules" -}}
- apiGroups: [""]
  resources: ["serviceaccounts", "configmaps"]
  verbs: ["get"]
- apiGroups: ["gateway.networking.k8s.io"]
  resources: ["httproutes"]
  verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
# Central Higress routes need the original publisher's target-tenant grant.
- apiGroups: ["gateway.networking.k8s.io"]
  resources: ["referencegrants"]
  verbs: ["get", "create", "delete"]
- apiGroups: ["ani.kubercloud.com"]
  resources: ["inferenceservices"]
  verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
- apiGroups: ["ani.kubercloud.com"]
  resources: ["inferenceservices/status", "inferenceservices/finalizers"]
  verbs: ["get", "update", "patch"]
- apiGroups: ["serving.kserve.io"]
  resources: ["inferenceservices", "llminferenceservices"]
  verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
- apiGroups: ["serving.kserve.io"]
  resources: ["inferenceservices/status", "inferenceservices/finalizers", "llminferenceservices/status", "llminferenceservices/finalizers"]
  verbs: ["get", "update", "patch"]
- apiGroups: ["apps"]
  resources: ["deployments"]
  verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
- apiGroups: ["batch"]
  resources: ["jobs"]
  verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
- apiGroups: ["leaderworkerset.x-k8s.io"]
  resources: ["leaderworkersets"]
  verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
- apiGroups: [""]
  resources: ["pods"]
  verbs: ["get", "list", "watch", "delete"]
# Secret write access remains only for the model materializer's own
# per-generation download credential and its cleanup. Inference never writes
# the shared tenant image pull Secret: Resource is its single writer, and
# Inference only reads the ensured object by the frozen reference.
- apiGroups: [""]
  resources: ["services", "persistentvolumeclaims", "secrets"]
  verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
- apiGroups: ["apps"]
  resources: ["replicasets", "statefulsets"]
  verbs: ["get"]
- apiGroups: [""]
  resources: ["pods/log"]
  verbs: ["get"]
- apiGroups: [""]
  resources: ["events"]
  verbs: ["get", "list"]
{{- end -}}

{{- define "ani-inference.runtimeEnv" -}}
- name: POD_NAMESPACE
  valueFrom:
    fieldRef:
      fieldPath: metadata.namespace
- name: POD_UID
  valueFrom:
    fieldRef:
      fieldPath: metadata.uid
- name: POD_IP
  valueFrom:
    fieldRef:
      fieldPath: status.podIP
- name: ANI_SERVER_SHUTDOWN_TIMEOUT
  value: 10s
- name: ANI_SERVER_GRPC_ADDR
  value: {{ printf "0.0.0.0:%d" (int .Values.service.grpcPort) | quote }}
- name: ANI_SERVER_GRPC_TIMEOUT
  value: {{ default "10s" .Values.service.grpcTimeout | quote }}
- name: ANI_SERVER_ADMIN_ADDR
  value: {{ printf "0.0.0.0:%d" (int .Values.service.adminPort) | quote }}
- name: ANI_INFERENCE_LWS_WEBHOOK_CERT_DIR
  value: /var/run/secrets/inference-lws-webhook
- name: ANI_SERVER_TLS_CA_FILE
  value: {{ printf "%s/%s" (trim .Values.serverTLS.mountPath) (trim .Values.serverTLS.caKey) | quote }}
- name: ANI_SERVER_TLS_CERT_FILE
  value: {{ printf "%s/%s" (trim .Values.serverTLS.mountPath) (trim .Values.serverTLS.certKey) | quote }}
- name: ANI_SERVER_TLS_KEY_FILE
  value: {{ printf "%s/%s" (trim .Values.serverTLS.mountPath) (trim .Values.serverTLS.keyKey) | quote }}
- name: ANI_DATABASE_DSN
  valueFrom:
    secretKeyRef:
      name: {{ required "database.existingSecret is required" .Values.database.existingSecret }}
      key: {{ required "database.secretKey is required" .Values.database.secretKey }}
- name: ANI_INFERENCE_ACCESS_KEY_ENCRYPTION_KEY_FILE
  value: {{ printf "%s/%s" (trim .Values.accessKeyEncryption.mountPath) (trim .Values.accessKeyEncryption.secretKey) | quote }}
- name: ANI_INFERENCE_NAMESPACE
  valueFrom:
    fieldRef:
      fieldPath: metadata.namespace
- name: ANI_INFERENCE_RUNTIME_CLUSTER_ID
  value: {{ required "inferenceRuntime.clusterID is required" (trim .Values.inferenceRuntime.clusterID) | quote }}
- name: ANI_HOSTPATH_INIT_IMAGE
  value: {{ include "ani-common.registryImage" (dict "root" $ "image" (include "ani-inference.image" .)) | quote }}
- name: ANI_INFERENCE_HOSTPATH_MOUNTS
  value: {{ .Values.hostPathMounts | toJson | quote }}
- name: ANI_INFERENCE_NAMESPACE_UID
  value: {{ required "inferenceRuntime.namespaceUID is required" (trim .Values.inferenceRuntime.namespaceUID) | quote }}
- name: ANI_HIGRESS_PUBLIC_BASE_URL
  value: {{ required "higress.publicBaseURL is required" (trim .Values.higress.publicBaseURL) | quote }}
- name: ANI_HIGRESS_GATEWAY_NAMESPACE
  value: {{ required "higress.gatewayNamespace is required" (trim .Values.higress.gatewayNamespace) | quote }}
- name: ANI_HIGRESS_GATEWAY_NAME
  value: {{ required "higress.gatewayName is required" (trim .Values.higress.gatewayName) | quote }}
- name: ANI_HIGRESS_PATH_PREFIX
  value: {{ .Values.higress.pathPrefix | quote }}
- name: ANI_HIGRESS_ROUTE_PREFIX
  value: {{ .Values.higress.routePrefix | quote }}
- name: ANI_HIGRESS_BOOTSTRAP_ROUTE_NAME
  value: {{ required "higress.bootstrapRouteName is required" (trim .Values.higress.bootstrapRouteName) | quote }}
- name: ANI_HIGRESS_BOOTSTRAP_SERVICE_NAME
  value: {{ required "higress.bootstrapServiceName is required" (trim .Values.higress.bootstrapServiceName) | quote }}
- name: ANI_HIGRESS_SKIP_BOOTSTRAP_ROUTE
  value: {{ not .Values.higress.manageBootstrapRoute | quote }}
- name: ANI_HIGRESS_RATE_LIMIT_NAMESPACE
  value: {{ .Values.higress.rateLimitNamespace | quote }}
- name: ANI_HIGRESS_RATE_LIMIT_PLUGIN
  value: {{ .Values.higress.rateLimitPlugin | quote }}
{{- if .Values.gatewayAuthz.enabled }}
- name: ANI_GATEWAY_MODELS_SERVICE_NAME
  value: {{ include "ani-inference.gatewayAuthzServiceName" . | quote }}
- name: ANI_GATEWAY_MODELS_SERVICE_PORT
  value: {{ .Values.gatewayAuthz.servicePort | quote }}
{{- end }}
- name: ANI_MODEL_GRPC_ADDR
  value: {{ required "model.grpcAddress is required" (trim .Values.model.grpcAddress) | quote }}
- name: ANI_IMAGE_RUNTIME_GRPC_ADDR
  value: {{ required "imageRegistry.grpcAddress is required" (trim .Values.imageRegistry.grpcAddress) | quote }}
- name: ANI_IMAGE_RUNTIME_CA_FILE
  value: {{ printf "%s/ca.crt" (trim .Values.imageRegistry.mountPath) | quote }}
- name: ANI_IMAGE_RUNTIME_CERT_FILE
  value: {{ printf "%s/tls.crt" (trim .Values.imageRegistry.mountPath) | quote }}
- name: ANI_IMAGE_RUNTIME_KEY_FILE
  value: {{ printf "%s/tls.key" (trim .Values.imageRegistry.mountPath) | quote }}
{{- if .Values.storageRuntime.grpcAddress }}
- name: ANI_STORAGE_RUNTIME_GRPC_ADDR
  value: {{ .Values.storageRuntime.grpcAddress | quote }}
- name: ANI_STORAGE_RUNTIME_CA_FILE
  value: {{ printf "%s/ca.crt" (trim .Values.imageRegistry.mountPath) | quote }}
- name: ANI_STORAGE_RUNTIME_CERT_FILE
  value: {{ printf "%s/tls.crt" (trim .Values.imageRegistry.mountPath) | quote }}
- name: ANI_STORAGE_RUNTIME_KEY_FILE
  value: {{ printf "%s/tls.key" (trim .Values.imageRegistry.mountPath) | quote }}
{{- end }}
- name: ANI_IMAGE_TARGET_OS
  value: {{ required "imageRegistry.targetOS is required" (trim .Values.imageRegistry.targetOS) | quote }}
- name: ANI_IMAGE_TARGET_ARCH
  value: {{ required "imageRegistry.targetArchitecture is required" (trim .Values.imageRegistry.targetArchitecture) | quote }}
- name: ANI_IMAGE_TARGET_VARIANT
  value: {{ .Values.imageRegistry.targetVariant | quote }}
- name: ANI_MODEL_CA_FILE
  value: {{ printf "%s/%s" (trim .Values.model.tls.mountPath) (trim .Values.model.tls.caKey) | quote }}
- name: ANI_MODEL_CERT_FILE
  value: {{ printf "%s/%s" (trim .Values.model.tls.mountPath) (trim .Values.model.tls.certKey) | quote }}
- name: ANI_MODEL_KEY_FILE
  value: {{ printf "%s/%s" (trim .Values.model.tls.mountPath) (trim .Values.model.tls.keyKey) | quote }}
- name: ANI_MODEL_SERVER_NAME
  value: {{ required "model.tls.serverName is required" (trim .Values.model.tls.serverName) | quote }}
- name: ANI_MODEL_MATERIALIZER_IMAGE
  value: {{ include "ani-common.registryImage" (dict "root" . "image" (required "model.materializerImage is required" .Values.model.materializerImage)) | quote }}
- name: ANI_KUBERNETES_SERVICE_ACCOUNT
  value: {{ include "ani-inference.runtimeServiceAccountName" . | quote }}
- name: ANI_INFERENCE_CONTROL_SERVICE_ACCOUNT
  value: {{ include "ani-inference.serviceAccountName" . | quote }}
- name: ANI_TENANT_RUNTIME_ROLE
  value: {{ printf "%s-runtime" (include "ani-inference.fullname" .) | quote }}
- name: ANI_TENANT_IMAGE_PULL_ROLE
  value: {{ printf "%s-image-pull" (include "ani-inference.fullname" .) | quote }}
- name: ANI_RESOURCE_SERVICE_ACCOUNT
  value: {{ .Values.inferenceRuntime.resourceServiceAccount | quote }}
- name: ANI_MODEL_STORAGE_CLASS
  value: {{ .Values.model.storageClass | quote }}
{{- if .Values.model.downloadCA.configMap }}
- name: ANI_MODEL_DOWNLOAD_CA_CONFIGMAP
  value: {{ .Values.model.downloadCA.configMap | quote }}
- name: ANI_MODEL_DOWNLOAD_CA_KEY
  value: {{ required "model.downloadCA.key is required when configMap is set" (trim .Values.model.downloadCA.key) | quote }}
{{- end }}
{{- if .Values.accelerator.clusterID }}
- name: ANI_ACCELERATOR_CLUSTER_ID
  value: {{ .Values.accelerator.clusterID | quote }}
{{- end }}
{{- if .Values.accelerator.enabled }}
- name: ANI_ACCELERATOR_GRPC_ADDR
  value: {{ required "accelerator.grpcAddress is required when accelerator.enabled is true" .Values.accelerator.grpcAddress | quote }}
- name: ANI_ACCELERATOR_CA_FILE
  value: {{ .Values.accelerator.tls.caFile | quote }}
- name: ANI_ACCELERATOR_CERT_FILE
  value: {{ .Values.accelerator.tls.certFile | quote }}
- name: ANI_ACCELERATOR_KEY_FILE
  value: {{ .Values.accelerator.tls.keyFile | quote }}
- name: ANI_ACCELERATOR_SERVER_NAME
  value: {{ required "accelerator.serverName is required when accelerator.enabled is true" .Values.accelerator.serverName | quote }}
{{- end }}
{{- if .Values.governanceQuota.enabled }}
- name: ANI_GOVERNANCE_QUOTA_GRPC_ADDR
  value: {{ required "governanceQuota.grpcAddress is required" .Values.governanceQuota.grpcAddress | quote }}
- name: ANI_GOVERNANCE_QUOTA_SERVER_NAME
  value: {{ required "governanceQuota.serverName is required" .Values.governanceQuota.serverName | quote }}
- name: ANI_GOVERNANCE_QUOTA_CA_FILE
  value: /var/run/secrets/service-client/ca.crt
- name: ANI_GOVERNANCE_QUOTA_CERT_FILE
  value: /var/run/secrets/service-client/tls.crt
- name: ANI_GOVERNANCE_QUOTA_KEY_FILE
  value: /var/run/secrets/service-client/tls.key
{{- end }}
{{- end }}

{{- define "ani-inference.authzEnv" -}}
- name: ANI_GATEWAY_AUTHZ_ADDR
  value: {{ printf "0.0.0.0:%d" (int .Values.gatewayAuthz.servicePort) | quote }}
- name: ANI_GATEWAY_AUTHZ_TIMEOUT
  value: {{ .Values.gatewayAuthz.timeout | quote }}
- name: ANI_GATEWAY_AUTHZ_SOURCE
  value: {{ .Values.gatewayAuthz.sourceHeaderValue | quote }}
- name: ANI_INFERENCE_GRPC_ADDR
  # This is a sidecar: a Service endpoint requires the entire Pod
  # to be Ready, which would deadlock the sidecar's initial dial.
  value: {{ printf "127.0.0.1:%d" (int .Values.service.grpcPort) | quote }}
- name: ANI_INFERENCE_CA_FILE
  value: "/var/run/secrets/gateway-authz/server/ca.crt"
- name: ANI_INFERENCE_CLIENT_CERT_FILE
  value: {{ printf "%s/%s" (trim .Values.gatewayAuthz.tls.mountPath) (trim .Values.gatewayAuthz.tls.certKey) | quote }}
- name: ANI_INFERENCE_CLIENT_KEY_FILE
  value: {{ printf "%s/%s" (trim .Values.gatewayAuthz.tls.mountPath) (trim .Values.gatewayAuthz.tls.keyKey) | quote }}
- name: ANI_INFERENCE_SERVER_NAME
  value: {{ required "serverTLS.certificate.dnsName is required" (trim .Values.serverTLS.certificate.dnsName) | quote }}
- name: ANI_INFERENCE_CLIENT_IDENTITY
  value: {{ required "gatewayAuthz.tls.certificate.dnsName is required" (trim .Values.gatewayAuthz.tls.certificate.dnsName) | quote }}
{{- end }}
