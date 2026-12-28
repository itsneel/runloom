{{- define "runloom.platformMFA" -}}
{{- if dig "manageBrowserFlow" true .Values.platformAccess -}}
{{ .Files.Get "files/platform-mfa.sh" | trim }}
{{ .Files.Get "files/login-mfa.sh" | trim }}
configure_login_mfa {{ .Values.security.mfa.requireOnLogin }}
{{- end -}}
{{- end -}}
