export function platformSpec() {
  const string = { type: 'string' };

  const object = (properties) => ({ type: 'object', properties, additionalProperties: false });
  const role = { type: 'string', enum: ['', 'platform_admin', 'platform_staff'] };

  const page = (items) =>
    object({
      items: { type: 'array', items },
      total: { type: 'integer' },
      offset: { type: 'integer' },
      limit: { type: 'integer' },
    });
  const creationPolicy = {
    type: 'string',
    enum: ['restricted', 'open', 'locked'],
    description:
      'Restricted is the default on new and upgraded installations. Open allows first roots for verified users. Locked blocks all creation. Omitting this field on PUT preserves the stored policy.',
  };
  const settings = object({
    max_children: { type: 'integer', minimum: 0, maximum: 10 },
    maximum: { type: 'integer', const: 10 },
    creation_policy: creationPolicy,
  });
  const childPolicy = object({
    max_children: { type: 'integer', minimum: 0, maximum: 10 },
    default_max_children: { type: 'integer', minimum: 0, maximum: 10 },
    override: { type: ['integer', 'null'], minimum: 0, maximum: 10 },
    maximum: { type: 'integer', const: 10 },
  });
  const metadata = object({
    id: string,
    name: string,
    team_count: { type: 'integer' },
    member_count: { type: 'integer' },
    parent_id: string,
    child_count: { type: 'integer' },
    child_limit: childPolicy,
    deletion_child_count: { type: 'integer', minimum: 0 },
    can_delete: { type: 'boolean' },
    deletion_pending: { type: 'boolean' },
    deletion_running: {
      type: 'boolean',
      description: 'Cleanup is executing on the responding Auth instance.',
    },
  });
  const member = object({
    id: string,
    name: string,
    email: { type: 'string', format: 'email' },
    role,
  });
  const event = object(
    Object.fromEntries(
      ['actor', 'target', 'action', 'previous_role', 'role', 'reason', 'created_at'].map((k) => [
        k,
        string,
      ]),
    ),
  );

  const get = (operationId, summary, permission, schema, paginated = false) => ({
    operationId,
    summary,
    description:
      'Required permission: ' + permission + '. Platform roles do not grant tenant-content access.',
    security: [{ platformBearer: [] }],
    ...(paginated
      ? {
          parameters: [
            { name: 'offset', in: 'query', schema: { type: 'integer', minimum: 0, default: 0 } },
            {
              name: 'limit',
              in: 'query',
              schema: { type: 'integer', minimum: 1, maximum: 100, default: 50 },
            },
          ],
        }
      : {}),
    responses: {
      200: { description: 'Success', content: { 'application/json': { schema } } },
      400: { description: 'Invalid request or last administrator protection' },
      401: { description: 'Verified human Studio token required; machine tokens rejected' },
      403: { description: 'Insufficient platform permission or recent MFA required' },
      503: { description: 'Identity database unavailable' },
    },
  });
  const timestamp = { type: 'string', format: 'date-time' };
  const count = { type: 'integer', minimum: 0 };
  const status = {
    type: 'string',
    enum: ['completed', 'running', 'failed', 'timed_out', 'cancelled', 'terminated', 'unknown'],
  };
  const schedule = object({
    id: string,
    organization: string,
    team: string,
    team_id: string,
    interval_seconds: count,
    paused: { type: 'boolean' },
    last_at: timestamp,
    last_status: status,
    next_at: timestamp,
  });
  const run = object({
    execution_id: string,
    run_id: string,
    started_at: timestamp,
    closed_at: timestamp,
    status,
    attempts: count,
    counts: object({ scanned: count, reconciled: count, skipped: count }),
    error_code: {
      type: 'string',
      enum: ['sweep_failed', 'sweep_timed_out', 'workflow_failed', 'workflow_timed_out'],
    },
  });

  const systemRead = (id, summary, schema, parameters) => {
    const operation = get(id, summary, 'platform.system-workflows.read', schema);
    operation.parameters = parameters;
    operation.responses[503] = { description: 'System workflow data unavailable' };
    return operation;
  };
  const history = systemRead(
    'getSystemWorkflowRuns',
    'Read webhook reconciliation history, newest first. Counts may be unavailable for older runs.',
    object({ items: { type: 'array', items: run, maxItems: 20 }, next_before: timestamp }),
    [
      { name: 'team', in: 'path', required: true, schema: { type: 'string', format: 'uuid' } },
      {
        name: 'window',
        in: 'query',
        description: 'Filter by start time before paging.',
        schema: { type: 'string', enum: ['1h', '6h', '24h', '7d', 'all'], default: '1h' },
      },
      {
        name: 'before',
        in: 'query',
        description: 'Exclusive start time from next_before. Keep the same window.',
        schema: timestamp,
      },
    ],
  );
  history.responses[404] = { description: 'Team or reconciliation schedule not found' };
  const identity = get(
    'getPlatformIdentity',
    'Read own role and permissions',
    'any verified human',
    object({
      role,
      permissions: { type: 'array', items: string },
      step_up_acr: string,
      organization_deletion_enabled: { type: 'boolean' },
    }),
  );
  identity.description =
    'Any verified Studio user can discover their role. Before the first platform administrator exists, this sign-in lookup can grant and audit the first assignment for the authenticated subject with a direct runloom-bootstrap-platform-admin mapping on the Studio client. A step_up_acr response requests fresh multi-factor authentication before granting access. Permissions remain empty until verification. Later lookups use Runloom assignments only. Platform roles do not grant tenant-content access.';
  identity.responses[503] = {
    description: 'Identity directory or initial Keycloak role lookup unavailable',
  };
  const provision = get(
    'provisionOrganization',
    'Create an independent organization for an existing Studio user without memberships or invitations. Locked policy blocks creation. Ownership for another person binds on their next verified Studio request.',
    'platform.organizations.configure',
    object({ id: string }),
  );
  provision.responses[201] = provision.responses[200];
  delete provision.responses[200];
  provision.requestBody = {
    required: true,
    content: {
      'application/json': {
        schema: {
          ...object({
            name: { type: 'string', minLength: 1, maxLength: 120 },
            owner_email: { type: 'string', format: 'email' },
          }),
          required: ['name', 'owner_email'],
        },
      },
    },
  };
  const assign = {
    ...get(
      'setPlatformRole',
      'Assign or remove platform access',
      'platform.staff.manage',
      object({ saved: { type: 'boolean' } }),
    ),
    requestBody: {
      required: true,
      content: {
        'application/json': {
          schema: {
            ...object({
              email: { type: 'string', format: 'email' },
              role,
              reason: { type: 'string', minLength: 3, maxLength: 300 },
            }),
            required: ['email', 'role', 'reason'],
          },
        },
      },
    },
  };

  const childOperation = (id, summary, write) => ({
    ...get(
      id,
      summary,
      write ? 'platform.organizations.configure' : 'platform.organizations.read',
      childPolicy,
    ),
    parameters: [{ name: 'org', in: 'path', required: true, schema: string }],
    description:
      'Root organizations only. Limits count children excluding the parent. Overrides replace the platform default, allow 0–10, and preserve existing children. Changes are audited. Keycloak administrators can override Runloom creation rules.',
  });
  return {
    openapi: '3.1.0',
    info: {
      title: 'Runloom Platform API',
      version: '1.0.0',
      description:
        'Separate platform administration. No team header is required. Existing users only; role changes are audited atomically and checked on every request. Platform access requires recent multi-factor authentication.',
    },
    servers: [{ url: '/api/v1/platform' }],
    components: {
      securitySchemes: { platformBearer: { type: 'http', scheme: 'bearer', bearerFormat: 'JWT' } },
    },
    paths: {
      '/me': { get: identity },
      '/organizations': {
        post: provision,
        get: get(
          'listPlatformOrganizations',
          'List organization metadata',
          'platform.organizations.read',
          page(metadata),
          true,
        ),
      },
      '/organizations/{org}/deletion': {
        post: {
          operationId: 'deleteOrganization',
          summary: 'Permanently remove an organization and its children or retry pending cleanup',
          description:
            'Requires platformAccess.organizationDeletionEnabled, platform_admin and recent MFA. The exact organization ID and an audit reason are required. Access is blocked before cleanup. Refresh the directory to check status. External objects, backups, platform audit and shared identities remain. Temporal removes execution history asynchronously.',
          security: [{ platformBearer: [] }],
          parameters: [
            { name: 'org', in: 'path', required: true, schema: { type: 'string', format: 'uuid' } },
          ],
          requestBody: {
            required: true,
            content: {
              'application/json': {
                schema: {
                  ...object({
                    confirm_id: { type: 'string', format: 'uuid' },
                    reason: {
                      type: 'string',
                      minLength: 3,
                      maxLength: 300,
                      description: '3 to 300 UTF-8 bytes after trimming.',
                    },
                  }),
                  required: ['confirm_id', 'reason'],
                },
              },
            },
          },
          responses: {
            200: {
              description: 'Cleanup completed and any Temporal deletion submitted',
              content: { 'application/json': { schema: object({ status: { const: 'deleted' } }) } },
            },
            202: {
              description: 'Cleanup pending',
              content: { 'application/json': { schema: object({ status: { const: 'pending' } }) } },
            },
            400: { description: 'Invalid confirmation, reason or target' },
            401: { description: 'Verified human Studio token required' },
            403: {
              description: 'Deletion disabled, insufficient platform role or recent MFA required',
            },
            404: { description: 'Organization missing or deletion already completed' },
            503: {
              description:
                'Directory or cleanup unavailable. Check pending status before retrying.',
            },
          },
        },
      },
      '/organization-settings': {
        get: get(
          'getOrganizationSettings',
          'Read organization creation policy and default child limit',
          'platform.organizations.configure',
          settings,
        ),
        put: {
          ...get(
            'setOrganizationSettings',
            'Set organization creation policy and default child limit, preserving existing organizations',
            'platform.organizations.configure',
            settings,
          ),
          requestBody: {
            required: true,
            content: {
              'application/json': {
                schema: {
                  ...object({
                    max_children: { type: 'integer', minimum: 0, maximum: 10 },
                    creation_policy: creationPolicy,
                  }),
                  required: ['max_children'],
                },
              },
            },
          },
        },
      },
      '/organizations/{org}/child-limit': {
        get: childOperation(
          'getOrganizationChildLimit',
          'Read effective organization child limit',
          false,
        ),
        put: {
          ...childOperation(
            'setOrganizationChildLimit',
            'Override child limit for one organization',
            true,
          ),
          requestBody: {
            required: true,
            content: {
              'application/json': {
                schema: {
                  ...object({ max_children: { type: 'integer', minimum: 0, maximum: 10 } }),
                  required: ['max_children'],
                },
              },
            },
          },
        },
        delete: childOperation(
          'resetOrganizationChildLimit',
          'Restore platform default for one organization',
          true,
        ),
      },
      '/staff': {
        get: get(
          'listPlatformStaff',
          'List platform assignments',
          'platform.staff.manage',
          page(member),
          true,
        ),
        put: assign,
      },
      '/audit': {
        get: get(
          'listPlatformAudit',
          'List newest platform access changes first',
          'platform.audit.read',
          page(event),
          true,
        ),
      },
      '/system-workflows': {
        get: systemRead(
          'listSystemWorkflows',
          'List webhook reconciliation schedules for up to 20 teams at a time.',
          object({
            items: { type: 'array', items: schedule, maxItems: 20 },
            total_teams: count,
            limit: count,
            offset: count,
            unavailable: count,
          }),
          [
            {
              name: 'offset',
              in: 'query',
              description: 'Number of teams to skip, including teams without a schedule.',
              schema: { ...count, default: 0 },
            },
          ],
        ),
      },
      '/system-workflows/{team}/runs': { get: history },
      '/health': {
        get: get(
          'getPlatformHealth',
          'Check configured service readiness',
          'platform.health.read',
          object({
            checked_at: { type: 'string', format: 'date-time' },
            items: {
              type: 'array',
              items: object({
                service: string,
                status: { type: 'string', enum: ['healthy', 'degraded', 'unavailable', 'unknown'] },
                detail: string,
                latency_ms: { type: 'integer' },
              }),
            },
          }),
        ),
      },
    },
  };
}
