{{- define "modeldev.revision" -}}ani-modeldev-r{{ .Release.Revision }}{{- end -}}
{{- define "modeldev.labels" -}}
app.kubernetes.io/part-of: ani-modeldev
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end -}}
{{- define "modeldev.security" -}}
runAsNonRoot: true
runAsUser: 10001
runAsGroup: 10001
readOnlyRootFilesystem: true
allowPrivilegeEscalation: false
capabilities: {drop: [ALL]}
{{- end -}}
{{- define "modeldev.podSecurity" -}}
runAsNonRoot: true
runAsUser: 10001
runAsGroup: 10001
fsGroup: 10001
seccompProfile: {type: RuntimeDefault}
{{- end -}}
{{- define "modeldev.materialInit" -}}
- name: install-modeldev-materials
  image: {{ .Values.images.webhook | quote }}
  imagePullPolicy: {{ .Values.images.pullPolicy }}
  command: [/usr/local/bin/ani-modeldev-webhook]
  args: [--copy-materials-from, /source, --copy-materials-to, /materials, --copy-materials-manifest-sha256, "$(BUNDLE_SHA256)"]
  env:
    - name: BUNDLE_SHA256
      valueFrom:
        configMapKeyRef: {name: {{ include "modeldev.revision" . }}, key: bundleSHA256}
  securityContext:
    {{- include "modeldev.security" . | nindent 4 }}
  volumeMounts:
    - {name: material-source, mountPath: /source, readOnly: true}
    - {name: materials, mountPath: /materials}
{{- end -}}
{{- define "modeldev.materialVolumes" -}}
- name: material-source
  configMap: {name: {{ include "modeldev.revision" . }}-materials, defaultMode: 0444}
- {name: materials, emptyDir: {}}
{{- end -}}
{{- define "modeldev.apiToken" -}}
- name: api-token
  projected:
    defaultMode: 0440
    sources:
      - serviceAccountToken: {audience: {{ .Values.kubernetes.tokenAudience | quote }}, expirationSeconds: 3600, path: token}
      - configMap: {name: kube-root-ca.crt, items: [{key: ca.crt, path: ca.crt}]}
      - downwardAPI: {items: [{path: namespace, fieldRef: {apiVersion: v1, fieldPath: metadata.namespace}}]}
{{- end -}}
{{- define "modeldev.kfpToken" -}}
- name: kfp-token
  projected:
    defaultMode: 0440
    sources:
      - serviceAccountToken:
          audience: {{ .Values.kfp.tokenAudience | quote }}
          expirationSeconds: 3600
          path: token
{{- end -}}

{{- define "ani-modeldev.fullname" -}}ani-modeldev{{- end -}}
