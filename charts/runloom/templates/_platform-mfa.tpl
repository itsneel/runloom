{{- define "runloom.platformMFA" -}}
{{- if dig "manageBrowserFlow" true .Values.platformAccess -}}
{{- .Files.Get "files/platform-mfa.sh" | trim -}}
{{- end -}}
{{- end -}}
