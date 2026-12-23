import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import test from 'node:test';

test('hosted security defaults apply on import and on the existing realm', () => {
  const manifest = execFileSync(
    'helm',
    [
      'template',
      'test',
      'charts/runloom',
      '--is-upgrade',
      '-f',
      'charts/runloom/values-production.yaml',
      '--set',
      'keycloak.enabled=true,keycloak.existingSecret=kc-passwords',
    ],
    { encoding: 'utf8' },
  );
  const realm = JSON.parse(manifest.split('runloom-realm.json: |')[1].split('\n---')[0]);
  assert.equal(realm.rememberMe, false);
  assert.equal(realm.ssoSessionMaxLifespan, 28800);
  assert.equal(realm.eventsEnabled, true);
  assert.equal(realm.adminEventsEnabled, true);
  assert.equal(realm.adminEventsDetailsEnabled, false);
  assert.equal(realm.eventsExpiration, 2592000);
  assert.match(realm.passwordPolicy, /length\(15\).*passwordHistory\(5\)/);
  assert.ok(manifest.includes('kc update realms/runloom -n'));
  assert.ok(manifest.includes('configure_platform_mfa'));
});

test('security upgrade preserves stronger policy, bounded sessions and unrelated settings', () => {
  const script = readFileSync('charts/runloom/files/realm-security.sh', 'utf8');
  for (const length of [12, 25]) {
    const result = spawnSync(
      'bash',
      [
        '-ec',
        `
      kc() {
        case "$1 $2" in
          'get realms/runloom')
            if [[ "$*" == *'--fields passwordPolicy'* ]]; then
              echo 'length(${length}) and digits(1) and passwordHistory(8)'
            else
              echo '{"accessTokenLifespan": 120,"ssoSessionMaxLifespan": 36000,"ssoSessionIdleTimeout": 900,"failureFactor": 3,"eventsExpiration": 86400}'
            fi ;;
          'update realms/runloom') echo "$@" ;;
          *) exit 1 ;;
        esac
      }
      ${script}
    `,
      ],
      { encoding: 'utf8' },
    );
    assert.equal(result.status, 0, result.stderr);
    assert.ok(
      result.stdout.includes(
        `length(${Math.max(length, 15)}) and digits(1) and passwordHistory(8)`,
      ),
    );
    for (const setting of [
      'ssoSessionMaxLifespan=28800',
      'accessTokenLifespan=120',
      'failureFactor=3',
      'eventsExpiration=86400',
      'ssoSessionIdleTimeout=900',
      'adminEventsDetailsEnabled=false',
    ]) {
      assert.ok(result.stdout.includes(setting), setting);
    }
    assert.doesNotMatch(result.stdout, /smtpServer|users=|clients=|roles=|eventsListeners/);
  }
});
