# Runloom realm password recovery

Use this command only for authorized password recovery on a dedicated Keycloak `runloom` realm. It affects **all organizations** in that realm. It runs from a trusted Linux or macOS workstation. No HTTP route, scheduled task or Helm upgrade invokes it.

## Before changing passwords

1. Verify administrator access. Preserve logs and backups. Restrict traffic, profile changes, registrations, identity linking and password recovery while preparing the inventory. Freeze automated directory updates. This is a point-in-time plan. Repeat the inventory after recovery to check for newly created or missed accounts.
2. Verify an independent administrator outside the affected realm with multi-factor authentication. Confirm private access to the intended Keycloak server and audit settings. Disable admin event representations and request body logging so password requests remain private. Protect the mail system, verify recovery addresses and test a reset with a disposable identity before continuing.
3. Use a short-lived administrator token authorized to list and read all users and credentials, manage users and sign out the realm. Store the raw token without a Bearer prefix in a restricted file. The command reads it for each request. Refresh the file atomically during long operations. Do not grant these privileges to Runloom application pods.
4. Build from the repository root. Use a fresh private recovery directory on protected local storage. The example uses Bash. The URL is the Keycloak base URL, including its configured path, without the admin realm suffix. HTTPS is required except for a trusted numeric loopback tunnel.

```bash
umask 077
make -C tools/runloom-operator build
tool=tools/runloom-operator/bin/runloom-recovery
state=/private/recovery/new-recovery
args=(--url https://identity.example.com/auth --token-file /private/recovery/admin.token --state "$state")
"$tool" "${args[@]}" --mode plan
```

## Review and invalidate

1. Inspect `plan.json` in the state directory and compare its count with the authoritative directory. It contains user IDs, identity hashes and actions. Protect the plan and journal as sensitive operational records. The plan changes no Keycloak state.
2. The command selects Keycloak users with local password credentials, including accounts with a linked identity and a local password. Accounts marked `manual` have a disabled account or lack a verified email. Their existing local password is invalidated, but no recovery email is sent. Arrange independent identity verification for them. Restrict access to self-service recovery until those mailboxes are trusted.
3. Federated storage users, service accounts and users without a password are skipped for password changes. Handle external identities at their provider. Revoke offline tokens, MCP tokens, API credentials and client secrets separately. The master realm is outside the command's scope.
4. **The reset phase signs out the whole realm and irreversibly replaces local passwords.** Copy the fingerprint from the reviewed plan output. Stop on an unexpected URL, scope or count. Every selected account receives a unique random temporary password, discarded immediately. Keycloak requires a password change. Sign-out runs before and after the batch. Keep network restrictions in place until issued access tokens have expired or have been independently revoked.

```bash
read -r -p 'Reviewed plan fingerprint? ' plan
"$tool" "${args[@]}" --mode reset --confirm "$plan"
"$tool" --mode report --state "$state"
```

## Deliver recovery links

**The email phase sends real mail.** Only run it after reset completes, recipients can reach Keycloak, and SMTP and recovery routes are trusted. The command rechecks identity and eligibility, then requests a 15-minute Update Password link for each enabled account with a verified mailbox. A successful request records acceptance by the provider. It does not establish receipt or completion.

```bash
"$tool" "${args[@]}" --mode email --confirm "$plan"
"$tool" --mode report --state "$state"
```

## Recovery and verification

1. On failure inspect `audit.jsonl` and correlate user IDs and UTC times with Keycloak admin events. The journal records phases and outcomes without temporary passwords, email addresses, tokens or provider bodies. Restrict access, retain an independent audit copy and record the operator identity in the recovery log.
2. Run only one recovery plan. Retry with the **same directory, URL and fingerprint** after fixing the cause. Completed entries are skipped. A crash after a remote request but before the journal write can repeat that request. If the journal is damaged or lost, stop and reconcile with the provider. Do not start another full reset to resend expired links. Use individual recovery after identity verification.
3. Password resets cannot be undone. Use verified recovery and investigate any identity changes before resolving failed entries. Check old login rejection, session termination, actual delivery, successful password replacement and normal sign-in with MFA. Reconcile skipped and manual accounts before restoring access.
4. See the [Keycloak Admin REST API](https://www.keycloak.org/docs-api/latest/rest-api/index.html) and [session management guidance](https://www.keycloak.org/docs/latest/server_admin/). This tool uses the users, credentials, reset-password, logout-all and execute-actions-email endpoints.
