import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import test from 'node:test';

function configure(binding = '', failOTP = '') {
  return spawnSync(
    'bash',
    [
      '-ec',
      `
        studio=studio-id
        kc() {
          echo "$@" >&2
          case "$1 $2" in
            'get clients/studio-id')
              # kcadm omits nested fields unless the projection names them explicitly.
              if [[ "$*" == *'authenticationFlowBindingOverrides(browser)'* ]]; then
                echo "$BINDING"
              else
                echo '{}'
              fi ;;
            'get realms/runloom') echo browser ;;
            'get authentication/flows/current') echo runloom-platform-v1-123 ;;
            'get authentication/flows/runloom-platform-v1-123/executions')
              if [[ "$FAIL_OTP" != yes ]]; then
                printf '%s\\n' '2,conditional-level-of-authentication,REQUIRED' '2,auth-otp-form,REQUIRED'
              fi ;;
            'create authentication/flows') echo new-flow ;;
            'create authentication/executions')
              if [[ "$*" == *auth-otp-form* && "$FAIL_OTP" == yes ]]; then return 1; fi
              echo step ;;
            'create authentication/executions/step/config'|'update clients/studio-id') ;;
            *) return 2 ;;
          esac
        }
        source charts/runloom/files/platform-mfa.sh
      `,
    ],
    { encoding: 'utf8', env: { BINDING: binding, FAIL_OTP: failOTP } },
  );
}

test('bundle binds Studio only after both mandatory MFA steps succeed', () => {
  const first = configure('{}');
  assert.equal(first.status, 0, first.stderr);
  assert.match(first.stderr, /loa-condition-level.*2.*loa-max-age.*0/);
  assert.match(first.stderr, /requirement=REQUIRED.*authenticator=auth-otp-form/);
  assert.match(first.stderr, /update clients\/studio-id.*authenticationFlowBindingOverrides/);
  const partial = configure('{}', 'yes');
  assert.notEqual(partial.status, 0);
  assert.doesNotMatch(partial.stderr, /update clients/);
});

test('repeat upgrades preserve a completed flow and refuse to replace custom flows', () => {
  const existing = configure('{"authenticationFlowBindingOverrides":{"browser":"current"}}');
  assert.equal(existing.status, 0, existing.stderr);
  assert.doesNotMatch(existing.stderr, /create |update /);
  const drift = configure('{"authenticationFlowBindingOverrides":{"browser":"current"}}', 'yes');
  assert.notEqual(drift.status, 0);
  assert.doesNotMatch(drift.stderr, /create |update /);
  const custom = configure('{"authenticationFlowBindingOverrides":{"browser":"custom"}}');
  assert.notEqual(custom.status, 0);
  assert.doesNotMatch(custom.stderr, /create |update /);
});

test('custom browser flows preserve matching MFA enforcement on Auth and Workflows', () => {
  const render = (acr) =>
    spawnSync(
      'helm',
      [
        'template',
        'platform',
        'charts/runloom',
        '--set',
        'platformAccess.manageBrowserFlow=false',
        '--set-string',
        'platformAccess.requiredACR=' + acr,
      ],
      { encoding: 'utf8' },
    );
  assert.notEqual(render('1').status, 0);
  const result = render('external-mfa');
  assert.equal(result.status, 0);
  assert.equal(result.stdout.match(/RUNLOOM_PLATFORM_REQUIRED_ACR: external-mfa/g)?.length, 2);
  assert.equal(result.stdout.includes('RUNLOOM_PLATFORM_ALLOW_PASSWORD_ONLY'), false);
});

test('disposable browser accounts use a six-digit authenticator code', async () => {
  const { totp } = await import('../platform-login.mjs');
  // RFC 6238 test key and timestamp. The bundled realm uses six digits.
  assert.equal(totp('GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ', 59000), '287082');
});

test('upgrades with legacy values still provision MFA unless explicitly operator-managed', () => {
  for (const [setting, managed] of [
    ['null', true],
    ['false', false],
  ]) {
    const result = spawnSync(
      'helm',
      [
        'template',
        'platform',
        'charts/runloom',
        '--is-upgrade',
        '--set',
        'consumer.provisioning.enabled=true,consumer.provisioning.existingSecret=local-provisioner,consumer.provisioning.adminURL=http://platform-runloom-keycloak:8080/auth',
        '--set',
        'platformAccess.manageBrowserFlow=' + setting,
      ],
      { encoding: 'utf8' },
    );
    assert.equal(result.status, 0);
    assert.equal(result.stdout.includes('configure_platform_mfa'), managed);
  }
});

test('organization deletion requires explicit Helm opt-in and keeps MFA mandatory', () => {
  const render = (...flags) =>
    spawnSync('helm', ['template', 'platform', 'charts/runloom', ...flags], {
      encoding: 'utf8',
    });
  const enabled = ['--set', 'platformAccess.organizationDeletionEnabled=true'];
  const normal = render();
  assert.equal(normal.status, 0, normal.stderr);
  assert.doesNotMatch(normal.stdout, /RUNLOOM_ORGANIZATION_DELETION_ENABLED|assistant-purge/);
  const result = render(...enabled, '--set', 'assistant.enabled=true');
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout.match(/RUNLOOM_ORGANIZATION_DELETION_ENABLED: "true"/g)?.length, 4);
  assert.equal(result.stdout.match(/RUNLOOM_ASSISTANT_PURGE_TOKEN_FILE:/g)?.length, 2);
  assert.notEqual(render(...enabled, '--set-string', 'platformAccess.requiredACR=1').status, 0);
});

test('login and sensitive actions have independent, upgrade-safe MFA controls', () => {
  const render = (...flags) =>
    spawnSync('helm', ['template', 'platform', 'charts/runloom', '--is-upgrade', ...flags], {
      encoding: 'utf8',
    });
  const base = render();
  assert.equal(base.status, 0, base.stderr);
  assert.doesNotMatch(base.stdout, /RUNLOOM_STEP_UP_ACTIONS|minimum.acr.value.*=2/);
  const login = render(
    '--set',
    'security.mfa.requireOnLogin=true,consumer.provisioning.enabled=true,consumer.provisioning.existingSecret=local-provisioner,consumer.provisioning.adminURL=http://platform-runloom-keycloak:8080/auth',
  );
  assert.equal(login.status, 0, login.stderr);
  assert.match(login.stdout, /minimum\.acr\.value/);
  assert.ok((login.stdout.match(/RUNLOOM_OIDC_REQUIRED_ACR: "2"/g) || []).length >= 3);
  assert.doesNotMatch(login.stdout, /RUNLOOM_STEP_UP_ACTIONS/);
  const step = render(
    '--set',
    'security.mfa.stepUp.enabled=true,security.mfa.stepUp.actions.connections=false,security.mfa.stepUp.actions.workflowPublishing=true,platformAccess.manageBrowserFlow=false',
  );
  assert.equal(step.status, 0, step.stderr);
  assert.equal(step.stdout.match(/RUNLOOM_STEP_UP_MAX_AGE: 5m/g)?.length, 2);
  assert.match(step.stdout, /RUNLOOM_STEP_UP_ACTIONS: mcp,roleManagement,serviceAccounts/);
  assert.match(step.stdout, /RUNLOOM_STEP_UP_ACTIONS: secrets,webhooks,workflowPublishing/);
  assert.notEqual(render('--set', 'security.mfa.stepUp.maxAge=0m').status, 0);
});

test('managed login MFA removes only owned attributes on rollback and refuses drift', () => {
  const configureLogin = (client, enabled) =>
    spawnSync(
      'bash',
      [
        '-ec',
        [
          'studio=studio-id',
          'kc(){ if [[ "$1" == get ]]; then echo "$CLIENT"; else echo "$@"; fi; }',
          'source charts/runloom/files/login-mfa.sh',
          'configure_login_mfa "$LOGIN"',
        ].join('\n'),
      ],
      {
        encoding: 'utf8',
        env: {
          CLIENT: JSON.stringify({ attributes: client }),
          LOGIN: String(enabled),
        },
      },
    );
  const managed = {
    'minimum.acr.value': '2',
    'acr.loa.map': '{"2":2}',
    'runloom.login.mfa': 'true',
  };
  assert.match(configureLogin({}, true).stdout, /minimum\.acr\.value/);
  const retry = configureLogin(managed, true);
  assert.equal(retry.status, 0, retry.stderr);
  assert.equal(retry.stdout, '');
  const rollback = configureLogin(managed, false);
  assert.equal(rollback.status, 0, rollback.stderr);
  assert.match(rollback.stdout, /minimum\.acr\.value"=null/);
  assert.match(rollback.stdout, /acr\.loa\.map"=null/);
  assert.match(rollback.stdout, /runloom\.login\.mfa"=null/);
  assert.notEqual(configureLogin({ ...managed, 'minimum.acr.value': '1' }, true).status, 0);
  assert.notEqual(configureLogin({ 'acr.loa.map': '{}' }, true).status, 0);
  assert.equal(configureLogin({ 'minimum.acr.value': '2' }, false).stdout, '');
});
