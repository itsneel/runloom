{{/* Cron day-of-month steps restart each month. Keep at least three
     opportunities per renewal window, using sub-day steps for short windows. */}}
{{- define "runloom.mtlsSchedule" -}}
{{- $days := int .Values.internalMTLS.renewBeforeDays -}}
{{- if .Values.internalMTLS.rotationSchedule -}}
{{- .Values.internalMTLS.rotationSchedule -}}
{{- else if lt $days 6 -}}
{{- printf "0 */%d * * *" (min 12 (mul 4 $days)) -}}
{{- else -}}
{{- printf "0 2 */%d * *" (min 10 (div $days 3)) -}}
{{- end -}}
{{- end -}}

{{- define "runloom.mtlsVolume" -}}
- name: internal-mtls
  secret:
    secretName: {{ include "runloom.fullname" .root }}-mtls-{{ .role }}
    defaultMode: 0440
    items:
      - {key: ca.crt, path: ca.crt}
      - {key: tls.crt, path: tls.crt}
      - {key: tls.key, path: tls.key}
{{- end -}}

{{- define "runloom.probe" -}}
{{- if and ((.root.Values.internalMTLS | default dict).enabled | default false) (has .role (list "management" "workflows" "auth" "assistant" "worker")) }}
exec:
  command: ["/runloom-{{ .role }}", "mtls-probe", "{{ include "runloom.fullname" .root }}-{{ .role }}", "{{ ternary "8081" "8080" (eq .role "worker") }}", "{{ .path }}"]
{{- else }}
httpGet: {path: {{ .path }}, port: http}
{{- end -}}
{{- end -}}

{{- define "runloom.mtlsJob" -}}
{{- $cfg := .Values.internalMTLS | default dict -}}
backoffLimit: 4
activeDeadlineSeconds: 300
template:
  metadata:
    labels:
      app.kubernetes.io/instance: {{ .Release.Name }}
      app.kubernetes.io/component: mtls-issuer
  spec:
    serviceAccountName: {{ include "runloom.fullname" . }}-mtls
    automountServiceAccountToken: true
    restartPolicy: Never
    {{- with .Values.imagePullSecrets }}
    imagePullSecrets:
      {{- toYaml . | nindent 6 }}
    {{- end }}
    securityContext:
      runAsNonRoot: true
      runAsUser: 65532
      runAsGroup: 65532
      seccompProfile: {type: RuntimeDefault}
    containers:
      - name: issuer
        image: {{ printf "%s:%s" .Values.images.gateway.repository .Values.images.gateway.tag | quote }}
        imagePullPolicy: {{ .Values.images.gateway.pullPolicy }}
        command: ["/runloom-gateway"]
        args:
          - mtls-rotate
          - "--prefix={{ include "runloom.fullname" . }}"
          - "--ca-days={{ int $cfg.caValidityDays }}"
          - "--cert-days={{ int $cfg.certificateValidityDays }}"
          - "--renew-days={{ int $cfg.renewBeforeDays }}"
          - "--assistant={{ .Values.assistant.enabled }}"
          {{- if (.Values.serviceTokenRotation | default dict).enabled }}
          - "--token-rotation"
          {{- end }}
        securityContext:
          allowPrivilegeEscalation: false
          readOnlyRootFilesystem: true
          capabilities: {drop: [ALL]}
        resources:
          requests: {cpu: 10m, memory: 16Mi}
          limits: {memory: 64Mi}
{{- end -}}
