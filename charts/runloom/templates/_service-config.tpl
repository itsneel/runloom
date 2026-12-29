{{- define "runloom.deploymentConfig" -}}
{{- $ := .root -}}
{{- $component := .component -}}
{{- if not $.Values.splitServices.enabled -}}
{{- fail "The monolith was removed. splitServices.enabled must be true; provision the three service databases and credentials before installing." -}}
{{- else -}}
{{- $baseComponent := "api" -}}
{{- if eq $component "worker" }}{{- $baseComponent = "worker" }}{{- end -}}
{{- $c := fromYaml (include "runloom.runtimeConfig" (dict "root" $ "component" $baseComponent)) -}}
{{- if eq $component "api" -}}
{{- $c = dict "RUNLOOM_API_ADDRESS" "0.0.0.0:8080" -}}
{{- if include "runloom.studioMCPController" $ -}}
{{- $_ := set $c "RUNLOOM_MCP_STUDIO_HOST" (urlParse $.Values.auth.publicURL).host -}}
{{- end -}}
{{- if $.Values.consumerIngress.enabled -}}
{{- $_ := set $c "RUNLOOM_CONSUMER_HOST" $.Values.consumerIngress.host -}}
{{- $_ := set $c "RUNLOOM_CONSUMER_EXCHANGE" (toString $.Values.consumer.tokenEndpoint.enabled) -}}
{{- end -}}
{{- if $.Values.assistant.enabled -}}
{{- $_ := set $c "RUNLOOM_ASSISTANT_URL" (printf "http://%s-assistant:8080" (include "runloom.fullname" $)) -}}
{{- end -}}
{{- else -}}
{{- $owner := $component -}}{{- if eq $component "worker" }}{{- $owner = "workflows" }}{{- end -}}
{{- $_ := set $c "RUNLOOM_DATABASE_NAME" (required (printf "splitServices.databases.%s.name is required" $owner) (index $.Values.splitServices.databases $owner).name) -}}
{{- if ($.Values.serviceTokenRotation | default dict).enabled -}}
{{- $_ := set $c "RUNLOOM_SERVICE_TOKEN_FILE" "/var/run/runloom-service/credentials.json" -}}
{{- $_ := set $c "RUNLOOM_SERVICE_RELOAD_SECONDS" (toString $.Values.serviceTokenRotation.reloadIntervalSeconds) -}}
{{- else -}}
{{- $_ := set $c "RUNLOOM_SERVICE_TOKEN_FILE" "/var/run/runloom-service/token" -}}
{{- $_ := set $c "RUNLOOM_SERVICE_TRUST_FILE" "/var/run/runloom-trust/trust.json" -}}
{{- end -}}
{{- if not (has $component (list "workflows" "worker")) }}{{- $_ := unset $c "RUNLOOM_SECRETS_KEY_FILE" }}{{- end -}}
{{- if has $component (list "workflows" "worker") -}}
{{- $_ := set $c "RUNLOOM_SELF_HTTP_HOSTS" (include "runloom.selfHTTPHosts" $) -}}
{{- $_ := set $c "RUNLOOM_PRIVATE_HTTP_HOSTS" (toJson (default (list) ($.Values.privateAccess | default dict).allowedHosts)) -}}
{{- $_ := set $c "RUNLOOM_DEBUG_LIVE_HTTP" (toString $.Values.debugger.liveHTTP) -}}
{{- $_ := set $c "RUNLOOM_DEBUG_PUBLISH_POLICY" $.Values.debugger.publishPolicy -}}
{{- $_ := set $c "RUNLOOM_DEVELOPER_MODE" (toString $.Values.global.developerMode) -}}
{{- $_ := set $c "RUNLOOM_DEVELOPER_HTTP_ADDRESSES" (toJson $.Values.global.developerHttpAddresses) -}}
{{- $_ := set $c "RUNLOOM_WEBHOOK_OPTIONS" (toJson (merge (dict "enabled" $.Values.webhooks.enabled) $.Values.webhooks.limits $.Values.webhooks.worker $.Values.webhooks.delivery $.Values.webhooks.signing $.Values.webhooks.retention $.Values.webhooks.reconciliation)) -}}
{{- end -}}
{{- if eq $component "workflows" -}}
{{- $_ := set $c "RUNLOOM_MAX_SECRETS_PER_TEAM" (toString $.Values.credentialLimits.secrets) -}}
{{- $_ := set $c "RUNLOOM_MAX_DATABASE_CONNECTIONS_PER_TEAM" (toString $.Values.credentialLimits.databaseConnections) -}}
{{- $_ := set $c "RUNLOOM_MAX_SLACK_CONNECTIONS_PER_TEAM" (toString $.Values.credentialLimits.slackConnections) -}}
{{- $_ := set $c "RUNLOOM_MAX_STORAGE_CONNECTIONS_PER_TEAM" (toString $.Values.credentialLimits.storageConnections) -}}
{{- if not (kindIs "invalid" $.Values.consumer.runRetentionDays) -}}
{{- $days := int $.Values.consumer.runRetentionDays -}}
{{- $minDays := add (int $.Values.temporal.retentionDays) 1 -}}
{{- if lt $days $minDays }}{{ fail (printf "consumer.runRetentionDays (%d) must be at least temporal.retentionDays + 1 (%d)" $days $minDays) }}{{ end -}}
{{- $_ := set $c "RUNLOOM_CONSUMER_RUN_RETENTION_DAYS" (toString $days) -}}
{{- end -}}
{{- end -}}
{{- if eq $component "auth" -}}
{{- $_ := set $c "RUNLOOM_MAX_TEAMS_PER_ORGANIZATION" (toString (default 5 ($.Values.organizationLimits | default dict).maxTeams)) -}}
{{- $_ := set $c "RUNLOOM_MAX_SERVICE_ACCOUNTS_PER_TEAM" (toString $.Values.credentialLimits.serviceAccounts) -}}
{{- end -}}
{{- if eq $component "workflows" -}}{{- $_ := set $c "RUNLOOM_REVIEW_UPLOAD_MAX_MB" (toString $.Values.reviewDashboard.uploads.maxSizeMB) -}}{{- end -}}
{{- if has $component (list "workflows" "worker") -}}
{{- $_ := set $c "RUNLOOM_FILE_MAX_SIZE_MB" (printf "%d" (int64 $.Values.fileOperations.maxSizeMB)) -}}
{{- with $.Values.fileOperations.identityGrants -}}
{{- $_ := set $c "RUNLOOM_STORAGE_IDENTITY_GRANTS" (mustToJson .) -}}
{{- end -}}
{{- end -}}
{{- if has $component (list "workflows" "worker") -}}
{{- if gt (int $.Values.codeRunner.maxPerTeam) (int $.Values.codeRunner.maxConcurrent) }}{{ fail "codeRunner.maxPerTeam must not exceed maxConcurrent" }}{{ end -}}
{{- $_ := set $c "RUNLOOM_CODE_MAX_CONCURRENT" (toString $.Values.codeRunner.maxConcurrent) -}}
{{- $_ := set $c "RUNLOOM_CODE_MAX_PER_TEAM" (toString $.Values.codeRunner.maxPerTeam) -}}
{{- $_ := set $c "RUNLOOM_DATABASE_NODE_ALLOWED_ADDRESSES" (join "," $.Values.databaseConnections.allowedAddresses) -}}
{{- $_ := set $c "TEMPORAL_NAMESPACE_PREFIX" (default (include "runloom.fullname" $) $.Values.temporal.namespacePrefix) -}}
{{- $_ := set $c "TEMPORAL_RETENTION_DAYS" (toString $.Values.temporal.retentionDays) -}}
{{- if $.Values.temporal.tls.enabled -}}
{{- $_ := set $c "TEMPORAL_TLS_ENABLED" "true" -}}
{{- $_ := set $c "TEMPORAL_TLS_SERVER_NAME" $.Values.temporal.tls.serverName -}}
{{- if $.Values.temporal.tls.existingSecret -}}
{{- if $.Values.temporal.tls.caKey }}{{- $_ := set $c "TEMPORAL_TLS_CA_FILE" "/var/run/runloom-temporal-tls/ca.crt" }}{{- end -}}
{{- if $.Values.temporal.tls.certKey -}}
{{- $_ := set $c "TEMPORAL_TLS_CERT_FILE" "/var/run/runloom-temporal-tls/tls.crt" -}}
{{- $_ := set $c "TEMPORAL_TLS_KEY_FILE" "/var/run/runloom-temporal-tls/tls.key" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $_ := set $c "RUNLOOM_ALLOW_LEGACY_PAYLOADS" (toString $.Values.executionSecurity.allowLegacyPayloads) -}}
{{- if or (include "runloom.workflowKeyring" $) ($.Values.workflowSecrets.rotation | default dict).enabled -}}
{{- $_ := set $c "RUNLOOM_PAYLOAD_KEYRING_FILE" "/var/run/runloom-payload-keys/keyring.json" -}}
{{- end -}}
{{- end -}}
{{- if ne $component "auth" -}}
{{- range $key := list "RUNLOOM_KEYCLOAK_ADMIN_URL" "RUNLOOM_KEYCLOAK_PROVISIONER_CLIENT_ID" "RUNLOOM_KEYCLOAK_PROVISIONER_SECRET_FILE" }}{{- $_ := unset $c $key }}{{- end -}}
{{- end -}}
{{- if and (eq $component "auth") $.Values.development.enabled (not $.Values.consumer.provisioning.enabled) -}}
{{- $_ := set $c "RUNLOOM_LOCAL_ORGANIZATION_BOOTSTRAP_PENDING" "true" -}}
{{- end -}}
{{- if has $component (list "auth" "management") -}}
{{- range $key := list "TEMPORAL_ADDRESS" "TEMPORAL_NAMESPACE" "RUNLOOM_TASK_QUEUE" }}{{- $_ := unset $c $key }}{{- end -}}
{{- end -}}
{{- end -}}
{{- $_ := set $c "RUNLOOM_AUTH_URL" (printf "http://%s-auth:8080" (include "runloom.fullname" $)) -}}
{{- $_ := set $c "RUNLOOM_WORKFLOWS_URL" (printf "http://%s-workflows:8080" (include "runloom.fullname" $)) -}}
{{- $_ := set $c "RUNLOOM_MANAGEMENT_URL" (printf "http://%s-management:8080" (include "runloom.fullname" $)) -}}
{{- if and $.Values.platformAccess.organizationDeletionEnabled (has $component (list "auth" "workflows" "management")) -}}
{{- $_ := set $c "RUNLOOM_ORGANIZATION_DELETION_ENABLED" "true" -}}
{{- if and (eq $component "auth") $.Values.assistant.enabled -}}
{{- $_ := set $c "RUNLOOM_ASSISTANT_PURGE_TOKEN_FILE" "/var/run/runloom-assistant-purge/token" -}}
{{- end -}}
{{- end -}}
{{- if has $component (list "auth" "workflows") -}}
{{- $acr := default "2" $.Values.platformAccess.requiredACR -}}
{{- if or (has $acr (list "0" "1")) (and (include "runloom.bundledKeycloak" $) (dig "manageBrowserFlow" true $.Values.platformAccess) (ne $acr "2")) -}}
{{- fail "platformAccess.requiredACR must require MFA. Bundled Keycloak uses level 2." -}}
{{- end -}}
{{- $policy := $.Values.security.mfa -}}
{{- if and (or $policy.requireOnLogin $policy.stepUp.enabled) (include "runloom.bundledKeycloak" $) (dig "manageBrowserFlow" true $.Values.platformAccess) (not $.Values.consumer.provisioning.enabled) -}}
{{- fail "Managed Studio MFA requires consumer.provisioning.enabled to configure bundled Keycloak" -}}
{{- end -}}
{{- if $policy.stepUp.enabled -}}
{{- $owned := list "mcp" "roleManagement" "serviceAccounts" -}}
{{- if eq $component "workflows" }}{{ $owned = list "connections" "secrets" "webhooks" "workflowPublishing" }}{{ end -}}
{{- $actions := list -}}
{{- range $action := $owned -}}
{{- if index $policy.stepUp.actions $action }}{{ $actions = append $actions $action }}{{ end -}}
{{- end -}}
{{- $_ := set $c "RUNLOOM_STEP_UP_ACTIONS" (join "," $actions) -}}
{{- $_ := set $c "RUNLOOM_STEP_UP_MAX_AGE" $policy.stepUp.maxAge -}}
{{- end -}}
{{- $_ := set $c "RUNLOOM_PLATFORM_REQUIRED_ACR" $acr -}}
{{- $_ := set $c "RUNLOOM_PLATFORM_MAX_AUTH_AGE" $.Values.platformAccess.maxAuthAge -}}
{{- end -}}
{{- if eq $component "auth" -}}
{{- if ($.Values.consumer.tokenEndpoint | default dict).enabled -}}
{{- $issuer := trimSuffix "/" $.Values.auth.issuer -}}
{{- if include "runloom.bundledKeycloak" $ -}}
{{- $issuer = printf "http://%s-keycloak:8080/auth/realms/runloom" (include "runloom.fullname" $) -}}
{{- else if not (hasPrefix "https://" $issuer) -}}
{{- fail "consumer.tokenEndpoint requires an HTTPS auth.issuer for external Keycloak" -}}
{{- end -}}
{{- $_ := set $c "RUNLOOM_CONSUMER_TOKEN_URL" (printf "%s/protocol/openid-connect/token" $issuer) -}}
{{- end -}}
{{- if and (include "runloom.bundledKeycloak" $) (eq (include "runloom.selfRegistration" $) "false") -}}
{{- $_ := set $c "RUNLOOM_PROVISION_INVITED_USERS" "true" -}}
{{- end -}}
{{- if $.Values.email.enabled -}}
{{- $c = mergeOverwrite $c (fromYaml (include "runloom.smtpConfig" $)) -}}
{{- $_ := set $c "RUNLOOM_STUDIO_PUBLIC_URL" $.Values.auth.publicURL -}}
{{- end -}}
{{- $_ := set $c "RUNLOOM_GATEWAY_URL" (printf "http://%s-api:8080" (include "runloom.fullname" $)) -}}
{{- $_ := set $c "RUNLOOM_WORKER_URL" (printf "http://%s-worker:8081" (include "runloom.fullname" $)) -}}
{{- if $.Values.assistant.enabled -}}
{{- $_ := set $c "RUNLOOM_ASSISTANT_URL" (printf "http://%s-assistant:8080" (include "runloom.fullname" $)) -}}
{{- end -}}
{{- end -}}
{{- if $.Values.observability.enabled -}}
{{- $_ := set $c "RUNLOOM_TELEMETRY_ENDPOINT" "http://127.0.0.1:4318" -}}
{{- end -}}
{{- if (($.Values.internalMTLS | default dict).enabled | default false) -}}
{{- $_ := set $c "RUNLOOM_INTERNAL_MTLS_NAME" (printf "%s-%s" (include "runloom.fullname" $) $component) -}}
{{- if eq $component "auth" }}{{ $_ := set $c "RUNLOOM_GATEWAY_URL" (printf "https://%s-api:8443" (include "runloom.fullname" $)) }}{{ end -}}
{{- range $key := list "RUNLOOM_AUTH_URL" "RUNLOOM_WORKFLOWS_URL" "RUNLOOM_MANAGEMENT_URL" "RUNLOOM_WORKER_URL" "RUNLOOM_ASSISTANT_URL" -}}
{{- if hasKey $c $key }}{{ $_ := set $c $key (replace "http://" "https://" (get $c $key)) }}{{ end -}}
{{- end -}}
{{- end -}}
{{- toYaml $c -}}
{{- end -}}
{{- end -}}
