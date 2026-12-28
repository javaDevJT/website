import test from 'node:test';
import assert from 'node:assert/strict';
import {
  CLOUDFLARED_DOWNLOADS_URL,
  getSSHHelpEntry,
  getSSHInstallAndConnectCommand,
  getSSHManual,
  parseSSHAccessStatus,
  shouldSuggestTerminalCommand,
  SSH_ALIAS_CONFIG,
  SSH_CONNECT_COMMAND,
  WINDOWS_INSTALL,
} from '../src/components/sshAccess.ts';

test('the connect command uses the configured Cloudflare Access ProxyCommand and guest account', () => {
  assert.equal(
    SSH_CONNECT_COMMAND,
    'ssh -o "ProxyCommand=cloudflared access ssh --hostname ssh.javadevjt.tech" guest@javadevjt.tech',
  );
});

test('SSH access only opens when the API explicitly enables it and supplies a fingerprint', () => {
  const validFingerprint = `SHA256:${'A'.repeat(43)}`;
  assert.deepEqual(parseSSHAccessStatus({ enabled: true, fingerprint: ` ${validFingerprint} ` }), {
    enabled: true,
    fingerprint: validFingerprint,
  });
  assert.deepEqual(parseSSHAccessStatus({ enabled: false, fingerprint: 'SHA256:hidden-key' }), {
    enabled: false,
    fingerprint: '',
  });
  assert.deepEqual(parseSSHAccessStatus({ enabled: true, fingerprint: '' }), { enabled: false, fingerprint: '' });
  assert.deepEqual(parseSSHAccessStatus({ enabled: true, fingerprint: `SHA256:${'a'.repeat(43)}` }), {
    enabled: false,
    fingerprint: '',
  });
  assert.deepEqual(parseSSHAccessStatus({ enabled: true, fingerprint: `SHA256:${'A'.repeat(42)}=` }), {
    enabled: false,
    fingerprint: '',
  });
  assert.deepEqual(parseSSHAccessStatus({ enabled: 'true', fingerprint: 'SHA256:wrong-type' }), {
    enabled: false,
    fingerprint: '',
  });
  assert.deepEqual(parseSSHAccessStatus(null), { enabled: false, fingerprint: '' });
});

test('SSH terminal help gives a ready command and fingerprint only while enabled', () => {
  const enabled = { enabled: true, fingerprint: `SHA256:${'A'.repeat(43)}` };
  assert.match(getSSHManual(enabled), new RegExp(SSH_CONNECT_COMMAND.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')));
  assert.ok(getSSHManual(enabled).includes(enabled.fingerprint));
  assert.match(getSSHHelpEntry(enabled), /ssh.*Cloudflare Tunnel/);
  assert.equal(shouldSuggestTerminalCommand('ssh', enabled), true);
  assert.equal(shouldSuggestTerminalCommand('ssh', null), false);
  assert.equal(shouldSuggestTerminalCommand('help', null), true);

  const unavailable = getSSHManual({ enabled: false, fingerprint: '' });
  assert.match(unavailable, /currently unavailable/);
  assert.doesNotMatch(unavailable, /ssh -o/);
  assert.equal(getSSHHelpEntry(null), '');
});

test('setup commands are explicit and connect only after successful installation', () => {
  assert.equal(
    getSSHInstallAndConnectCommand('macos'),
    `brew install cloudflared && ${SSH_CONNECT_COMMAND}`,
  );
  assert.equal(getSSHInstallAndConnectCommand('linux'), `sudo apt-get update && sudo apt-get install cloudflared && ${SSH_CONNECT_COMMAND}`);
  assert.equal(getSSHInstallAndConnectCommand('windows'), null);
  assert.equal(WINDOWS_INSTALL, 'winget install --exact --id Cloudflare.cloudflared --source winget');
  assert.equal(CLOUDFLARED_DOWNLOADS_URL, 'https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/downloads/');
});

test('the optional alias config resolves ssh javadevjt.tech to the same Access hostname', () => {
  assert.equal(SSH_ALIAS_CONFIG, [
    'Host javadevjt.tech',
    '  HostName javadevjt.tech',
    '  User guest',
    '  ProxyCommand cloudflared access ssh --hostname ssh.javadevjt.tech',
  ].join('\n'));
});
