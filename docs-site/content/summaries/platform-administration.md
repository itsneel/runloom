# Platform administration

Platform roles are separate from organization and team administration.

## Use the console

Sign in with a platform account and open `/platform` on your Studio origin. Platform-only staff go directly to the console after login.

| Role | Access |
| --- | --- |
| Platform staff | View platform identity, service health and organization metadata |
| Platform administrator | Also manage staff access and view platform audit events |

Neither role automatically grants access to tenant workflows or their data. An organization administrator can hold a separate platform role.

## Set up the first administrator

This works only before the first administrator has been assigned.

1. In Keycloak, open the Studio client's **Roles** tab. Helm provisions `runloom-bootstrap-platform-admin` for bundled Keycloak. In an externally managed or existing Compose realm, create it if missing.
2. Under **Users → Role mapping**, assign the client role directly to one verified user. Have them sign in to Studio with multi-factor authentication.
3. Confirm access in **Platform → Staff & access**, then remove the Keycloak mapping. Runloom keeps the assignment and manages all later changes.

## Local versus hosted

Local setup creates separate platform admin/staff accounts and prints their defaults. Existing passwords and platform access are preserved.

Never use public local passwords for hosted deployments. Hosted access also requires the configured authentication strength and session-age checks. Expand the reference for provisioning and restrictions.
