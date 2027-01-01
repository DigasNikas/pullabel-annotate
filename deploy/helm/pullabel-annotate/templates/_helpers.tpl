{{- define "pullabel.name" -}}
{{- .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "pullabel.fullname" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "pullabel.labels" -}}
app.kubernetes.io/name: {{ include "pullabel.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end -}}

{{- define "pullabel.selectorLabels" -}}
app.kubernetes.io/name: {{ include "pullabel.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "pullabel.image" -}}
{{- if .Values.image.digest -}}
{{- printf "%s@%s" .Values.image.repository .Values.image.digest -}}
{{- else -}}
{{- printf "%s:%s" .Values.image.repository (default .Chart.AppVersion .Values.image.tag) -}}
{{- end -}}
{{- end -}}

{{- define "pullabel.dbSecretName" -}}
{{- default (printf "%s-db" (include "pullabel.fullname" .)) .Values.database.existingSecret -}}
{{- end -}}

{{/* How Pullabel's own commands are run in this release. */}}
{{- define "pullabel.command" -}}
kubectl exec --namespace {{ .Release.Namespace }} deploy/{{ include "pullabel.fullname" . }} -- /pullabel-annotate
{{- end -}}

{{/* Fails the render on settings that can't work. */}}
{{- define "pullabel.validate" -}}
{{- if and (not .Values.database.url) (not .Values.database.existingSecret) -}}
{{- fail "set database.url or database.existingSecret" -}}
{{- end -}}
{{- if and (hasPrefix "sqlite" .Values.database.url) (gt (int .Values.replicaCount) 1) -}}
{{- fail "SQLite supports a single replica only: use Postgres, or set replicaCount: 1" -}}
{{- end -}}
{{- end -}}
