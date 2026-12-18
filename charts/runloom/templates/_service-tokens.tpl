{{/* Leave several opportunities to advance the handoff inside the renewal window.
     Cron field steps restart on each hour/day boundary. */}}
{{- define "runloom.tokenSchedule" -}}
{{- $cfg := .Values.serviceTokenRotation -}}
{{- $minutes := min 480 (mul $cfg.gracePeriodHours 20) (mul (sub (mul $cfg.renewBeforeDays 24) $cfg.gracePeriodHours) 10) -}}
{{- if $cfg.rotationSchedule -}}
{{- $cfg.rotationSchedule -}}
{{- else if lt $minutes 60 -}}
{{- printf "*/%d * * * *" $minutes -}}
{{- else -}}
{{- printf "0 */%d * * *" (div $minutes 60) -}}
{{- end -}}
{{- end -}}

{{- define "runloom.tokenJob" -}}
{{- $root := .root -}}
{{- $cfg := $root.Values.serviceTokenRotation -}}
{{- $base := include "runloom.fullname" $root -}}
{{- $seed := and .bootstrap $root.Release.IsUpgrade -}}
{{- $tls := and (not .bootstrap) (($root.Values.internalMTLS | default dict).enabled | default false) -}}
backoffLimit: 2
activeDeadlineSeconds: 300
template:
  metadata:
    labels:
      app.kubernetes.io/instance: {{ $root.Release.Name }}
      app.kubernetes.io/component: token-rotator
  spec:
    serviceAccountName: {{ $base }}-tokens
    automountServiceAccountToken: true
    restartPolicy: Never
    {{- with $root.Values.imagePullSecrets }}
    imagePullSecrets:
      {{- toYaml . | nindent 6 }}
    {{- end }}
    securityContext:
      runAsNonRoot: true
      runAsUser: 65532
      runAsGroup: 65532
      fsGroup: 65532
      seccompProfile: {type: RuntimeDefault}
    containers:
      - name: rotator
        image: {{ printf "%s:%s" $root.Values.images.gateway.repository $root.Values.images.gateway.tag | quote }}
        imagePullPolicy: {{ $root.Values.images.gateway.pullPolicy }}
        command: ["/runloom-gateway"]
        args:
          - service-token-rotate
          - "--prefix={{ $base }}"
          - "--release={{ $root.Release.Name }}"
          - "--interval-days={{ int $cfg.rotationIntervalDays }}"
          - "--renew-days={{ int $cfg.renewBeforeDays }}"
          - "--grace-hours={{ int $cfg.gracePeriodHours }}"
          - "--dedicated={{ and $root.Values.webhooks.enabled $root.Values.webhooks.worker.dedicated }}"
          {{- if .bootstrap }}
          - "--bootstrap={{ ternary "upgrade" "install" $root.Release.IsUpgrade }}"
          {{- else if $tls }}
          - "--mtls"
          {{- end }}
        securityContext:
          allowPrivilegeEscalation: false
          readOnlyRootFilesystem: true
          capabilities: {drop: [ALL]}
        resources:
          requests: {cpu: 10m, memory: 16Mi}
          limits: {memory: 128Mi}
        {{- if $seed }}
        volumeMounts:
          - {name: legacy, mountPath: /var/run/seed, readOnly: true}
    volumes:
      - name: legacy
        projected:
          defaultMode: 0440
          sources:
            {{- range $role := list "auth" "management" "worker" "workflows" }}
            - secret:
                name: {{ index $root.Values.splitServices.credentials $role | quote }}
                optional: true
                items: [{key: token, path: {{ $role }}}]
            {{- end }}
            - configMap:
                name: {{ $root.Values.splitServices.trustConfigMap | quote }}
                optional: true
                items: [{key: trust.json, path: trust.json}]
        {{- else if $tls }}
        volumeMounts:
          - {name: internal-mtls, mountPath: /var/run/runloom-mtls, readOnly: true}
    volumes:
      {{- include "runloom.mtlsVolume" (dict "root" $root "role" "rotator") | nindent 6 }}
        {{- end }}
{{- end -}}
