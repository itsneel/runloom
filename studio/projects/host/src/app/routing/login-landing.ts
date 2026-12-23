// Choose a default home only after OIDC callback processing and verified role lookup.
// Explicit deep links remain intact; backend authorization still controls access.
export function loginLanding(
  path: string,
  platformRole: string,
  hasMembership = true,
  platformVerificationPending = false,
): string | undefined {
  const pathname = path.split(/[?#]/, 1)[0].replace(/\/$/, '');
  if (!['', '/workflows'].includes(pathname)) return undefined;
  if (platformVerificationPending || ['platform_admin', 'platform_staff'].includes(platformRole))
    return '/platform/health';
  return hasMembership ? undefined : '/management/organization';
}
