{{- define "vowtro.name" -}}
{{- if contains "vowtro" .Release.Name }}{{ .Release.Name | trunc 50 | trimSuffix "-" }}{{ else }}{{ printf "%s-vowtro" .Release.Name | trunc 50 | trimSuffix "-" }}{{ end }}
{{- end }}

{{- define "vowtro.selector" -}}
app.kubernetes.io/name: vowtro
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "vowtro.labels" -}}
{{ include "vowtro.selector" . }}
app.kubernetes.io/version: {{ .Values.image.tag | default .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end }}

{{- define "vowtro.image" -}}
{{ .Values.image.repository }}{{ if .Values.image.digest }}@{{ .Values.image.digest }}{{ else }}:{{ .Values.image.tag | default .Chart.AppVersion }}{{ end }}
{{- end }}

{{- define "vowtro.pod" -}}
automountServiceAccountToken: false
{{- with .Values.imagePullSecrets }}
imagePullSecrets: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.nodeSelector }}
nodeSelector: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.tolerations }}
tolerations: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.affinity }}
affinity: {{ toYaml . | nindent 2 }}
{{- end }}
{{- end }}

{{/* What the strictest pod rules of Kubernetes, called "restricted", ask for, and a disk that nothing can write to. */}}
{{- define "vowtro.locked" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities: { drop: [ALL] }
{{- end }}

{{- define "vowtro.env" -}}
- { name: VOWTRO_BASE_URL, value: {{ .Values.baseURL | quote }} }
- { name: GOMEMLIMIT, value: 400MiB }
{{- if .Values.ingress.enabled }}
- { name: VOWTRO_TRUST_PROXY, value: "true" }
{{- end }}
{{- if .Values.metrics.enabled }}
- { name: VOWTRO_METRICS_ADDR, value: ":{{ .Values.metrics.port }}" }
{{- end }}
{{- if .Values.systemSecretsName }}
- { name: VOWTRO_SECRETS_DIR, value: /secrets }
{{- end }}
{{- range $k, $v := .Values.env }}
- { name: {{ $k }}, value: {{ $v | quote }} }
{{- end }}
{{- end }}
