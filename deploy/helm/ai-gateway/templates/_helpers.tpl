{{/*
Expand the name of the chart.
*/}}
{{- define "ai-gateway.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "ai-gateway.fullname" -}}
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
{{- define "ai-gateway.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "ai-gateway.labels" -}}
helm.sh/chart: {{ include "ai-gateway.chart" . }}
{{ include "ai-gateway.selectorLabels" . }}
app.kubernetes.io/part-of: {{ include "ai-gateway.name" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "ai-gateway.selectorLabels" -}}
app: {{ include "ai-gateway.fullname" . }}
app.kubernetes.io/name: {{ include "ai-gateway.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: gateway
{{- end }}

{{/*
Built-in Redis fullname
*/}}
{{- define "ai-gateway.redis.fullname" -}}
{{- printf "%s-redis" (include "ai-gateway.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Built-in Redis selector labels
*/}}
{{- define "ai-gateway.redis.selectorLabels" -}}
app: {{ include "ai-gateway.redis.fullname" . }}
app.kubernetes.io/name: {{ include "ai-gateway.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: redis
{{- end }}

{{/*
Secret name holding gateway sensitive env vars
*/}}
{{- define "ai-gateway.secretName" -}}
{{- if .Values.secret.existingSecret }}
{{- .Values.secret.existingSecret }}
{{- else }}
{{- printf "%s-secrets" (include "ai-gateway.fullname" .) }}
{{- end }}
{{- end }}

{{/*
Effective REDIS_ADDRS value
*/}}
{{- define "ai-gateway.redisAddrs" -}}
{{- if .Values.redis.enabled }}
{{- printf "%s:6379" (include "ai-gateway.redis.fullname" .) }}
{{- else }}
{{- .Values.config.redisAddrs }}
{{- end }}
{{- end }}
