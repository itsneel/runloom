{{- define "runloom.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- define "runloom.publicPort" -}}
{{- $url := urlParse .Values.auth.publicURL -}}
{{- default (ternary "443" "80" (eq $url.scheme "https")) (trimPrefix ":" (regexFind ":[0-9]+$" $url.host)) -}}
{{- end -}}
{{- define "runloom.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 48 | trimSuffix "-" -}}
{{- else if contains (include "runloom.name" .) .Release.Name -}}
{{- .Release.Name | trunc 48 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name (include "runloom.name" .) | trunc 48 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{/* The template alone can change before the first Recreate cutover finishes. */}}
{{- define "runloom.workflowsUpgradeStrategy" -}}
{{- $format := dig "spec" "template" "metadata" "annotations" "runloom.io/consumer-admissions" "" . -}}
{{- $generation := dig "metadata" "generation" 0 . | int64 -}}
{{- $status := .status | default dict -}}
{{- $updated := $status.updatedReplicas | int -}}
{{- $observed := and (gt $generation 0) (ge ($status.observedGeneration | int64) $generation) -}}
{{- $allUpdated := and (gt $updated 0) (eq $updated ($status.replicas | int)) -}}
{{- if and (eq $format "per-run-v1") $observed $allUpdated -}}
RollingUpdate
{{- else -}}
Recreate
{{- end -}}
{{- end -}}
{{- define "runloom.labels" -}}
app.kubernetes.io/name: {{ include "runloom.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | quote }}
{{- end -}}
{{- define "runloom.temporalAddress" -}}
{{- if .Values.development.enabled -}}
{{- printf "%s-temporal:7233" (include "runloom.fullname" .) -}}
{{- else -}}
{{- required "temporal.address is required when development.enabled=false" .Values.temporal.address -}}
{{- end -}}
{{- end -}}
{{- define "runloom.serviceAccount" -}}
{{- if .root.Values.serviceAccount.create -}}
{{- printf "%s-%s" (default (include "runloom.fullname" .root) .root.Values.serviceAccount.name) .component -}}
{{- else -}}
{{- default "default" .root.Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}
{{- define "runloom.workflowSecret" -}}
{{- $external := .Values.workflowSecrets.externalSecret | default dict -}}
{{- if and $external.enabled .Values.workflowSecrets.existingSecret -}}
{{- fail "workflowSecrets.existingSecret and externalSecret.enabled are mutually exclusive" -}}
{{- end -}}
{{- if .Values.workflowSecrets.existingSecret -}}
{{- .Values.workflowSecrets.existingSecret -}}
{{- else if $external.enabled -}}
{{- default (printf "%s-workflow-key" (include "runloom.fullname" .)) $external.targetName -}}
{{- else if .Values.development.enabled -}}
{{- printf "%s-workflow-key" (include "runloom.fullname" .) -}}
{{- end -}}
{{- end -}}

{{/* An explicitly disabled bundle must override local development defaults. */}}
{{- define "runloom.bundledKeycloak" -}}
{{- if dig "enabled" .Values.development.enabled (.Values.keycloak | default dict) -}}true{{- end -}}
{{- end -}}

{{- define "runloom.accountSettings" -}}
{{- $recovery := .Values.auth.passwordRecoveryEnabled -}}
{{- if eq $recovery nil -}}
  {{- $recovery = and (not (empty (include "runloom.bundledKeycloak" .))) (or .Values.development.enabled (not (empty .Values.email.host))) -}}
{{- end -}}
{{- dict "emailRecovery" $recovery | toJson -}}
{{- end -}}

{{- define "runloom.consumerApiSettings" -}}
{{- $url := "/api/v1" -}}
{{- if .Values.consumerIngress.enabled -}}
{{- $url = printf "%s://%s/api/v1" .Values.consumerIngress.scheme (required "consumerIngress.host is required" .Values.consumerIngress.host) -}}
{{- end -}}
{{- dict "baseUrl" $url | toJson -}}
{{- end -}}
