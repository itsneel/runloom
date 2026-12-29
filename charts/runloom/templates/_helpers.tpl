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
{{/* Hash only the provider reference and release identity. A retry must keep the
     same immutable target even when Helm increments the release revision. */}}
{{- define "runloom.providerTarget" -}}
{{- $release := .root.Release -}}
{{- $store := .root.Values.workflowSecrets.externalSecret.secretStoreRef -}}
{{- $ref := .source.remoteRef -}}
{{- $identity := list $release.Namespace $release.Name (default "ClusterSecretStore" $store.kind) $store.name $ref.key (default "" $ref.property) -}}
{{- default (printf "rl-vault-%s" (sha256sum (toJson $identity) | trunc 20)) .source.targetName -}}
{{- end -}}

{{- define "runloom.workflowKeyring" -}}
{{- $external := .Values.workflowSecrets.externalSecret | default dict -}}
{{- if and $external.enabled $external.rotated (not .Values.executionSecurity.existingKeyringSecret) -}}
{{- printf "%s-ring" (include "runloom.workflowSecret" .) -}}
{{- else -}}
{{- .Values.executionSecurity.existingKeyringSecret | default "" -}}
{{- end -}}
{{- end -}}

{{- define "runloom.workflowSecret" -}}
{{- $external := .Values.workflowSecrets.externalSecret | default dict -}}
{{- if and $external.enabled .Values.workflowSecrets.existingSecret -}}
{{- fail "workflowSecrets.existingSecret and externalSecret.enabled are mutually exclusive" -}}
{{- end -}}
{{- if .Values.workflowSecrets.existingSecret -}}
{{- .Values.workflowSecrets.existingSecret -}}
{{- else if and $external.enabled $external.rotated -}}
{{- include "runloom.providerTarget" (dict "root" . "source" $external) -}}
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

{{- define "runloom.selfRegistration" -}}
{{- $enabled := .Values.auth.selfRegistrationEnabled -}}
{{- if eq $enabled nil -}}
  {{- $enabled = and .Values.development.enabled (not (empty (include "runloom.bundledKeycloak" .))) -}}
{{- end -}}
{{- $enabled -}}
{{- end -}}

{{- define "runloom.accountSettings" -}}
{{- $recovery := .Values.auth.passwordRecoveryEnabled -}}
{{- if eq $recovery nil -}}
  {{- $recovery = and (not (empty (include "runloom.bundledKeycloak" .))) (or .Values.development.enabled (not (empty .Values.email.host))) -}}
{{- end -}}
{{- dict "emailRecovery" $recovery "selfRegistration" (eq (include "runloom.selfRegistration" .) "true") | toJson -}}
{{- end -}}

{{- define "runloom.consumerApiSettings" -}}
{{- $url := "/api/v1" -}}
{{- if .Values.consumerIngress.enabled -}}
{{- $url = printf "%s://%s/api/v1" .Values.consumerIngress.scheme (required "consumerIngress.host is required" .Values.consumerIngress.host) -}}
{{- end -}}
{{- dict "baseUrl" $url | toJson -}}
{{- end -}}

{{- define "runloom.operatorContainer" -}}
{{- $image := required "Credential Jobs require images.operator. Upgrade with the new chart defaults and your installation values." .Values.images.operator -}}
image: {{ printf "%s:%s" $image.repository $image.tag | quote }}
imagePullPolicy: {{ $image.pullPolicy }}
command: ["/runloom-operator"]
{{- end -}}

{{/* GitOps renders can keep revision 1 across upgrades. Preserve the suffix
     when shortening the release prefix to fit the Job name limit. */}}
{{- define "runloom.bootstrapJobName" -}}
{{- $suffix := printf "-%s-%v-%s" .component .revision (sha256sum .spec | trunc 12) -}}
{{- $prefix := trunc (int (sub 63 (len $suffix))) .base | trimSuffix "-" -}}
{{- printf "%s%s" $prefix $suffix -}}
{{- end -}}

{{/* Workflow HTTP calls must never target this installation, even with a private grant. */}}
{{- define "runloom.selfHTTPHosts" -}}
{{- $hosts := list (urlParse .Values.auth.publicURL).hostname -}}
{{- range $ingress := list .Values.ingress .Values.consumerIngress -}}
{{- if $ingress.enabled -}}
{{- $hosts = append $hosts $ingress.host -}}
{{- end -}}
{{- end -}}
{{- if .Values.docs.enabled -}}
{{- $hosts = append $hosts (urlParse .Values.docs.publicURL).hostname -}}
{{- end -}}
{{- range $component := list "api" "ui" "auth" "workflows" "management" "worker" "assistant" "keycloak" "review-ui" "management-ui" "workflows-ui" "platform-ui" "docs" -}}
{{- $name := printf "%s-%s" (include "runloom.fullname" $) $component -}}
{{- $qualified := printf "%s.%s" $name $.Release.Namespace -}}
{{- $hosts = concat $hosts (list $name $qualified (printf "%s.svc" $qualified) (printf "%s.svc.cluster.local" $qualified)) -}}
{{- end -}}
{{- mustToJson (uniq (compact (concat $hosts (default (list) (.Values.privateAccess | default dict).additionalRunloomHosts)))) -}}
{{- end -}}

{{/* A nonempty controller identity enables the Studio MCP route, listener and policy together. */}}
{{- define "runloom.studioMCPController" -}}
{{- $ingress := .Values.ingress -}}
{{- if $ingress.controller -}}
{{ toYaml $ingress.controller }}
{{- else if and $ingress.enabled (eq $ingress.className "runloom-nginx") -}}
namespace: runloom-ingress
podLabels:
  app.kubernetes.io/name: nginx
  app.kubernetes.io/instance: runloom-ingress
{{- else if and $ingress.enabled (eq $ingress.className "nginx") -}}
namespace: ingress-nginx
podLabels:
  app.kubernetes.io/name: ingress-nginx
  app.kubernetes.io/instance: ingress-nginx
  app.kubernetes.io/component: controller
{{- end -}}
{{- end -}}
