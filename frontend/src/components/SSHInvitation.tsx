import React, { useState } from 'react';
import type { Theme } from '../hooks/useTheme';
import SSHCopyButton from './SSHCopyButton';
import {
  CLOUDFLARED_DOWNLOADS_URL,
  getSSHInstallAndConnectCommand,
  SSH_ALIAS_CONFIG,
  SSH_CONNECT_COMMAND,
  WINDOWS_INSTALL,
  type SSHAccessStatus,
  type SSHPlatform,
} from './sshAccess';

interface SSHInvitationProps {
  access: SSHAccessStatus;
  theme: Theme;
}

const SSHInvitation: React.FC<SSHInvitationProps> = ({ access, theme }) => {
  const [platform, setPlatform] = useState<SSHPlatform>(() => {
    if (/Win/i.test(navigator.platform)) return 'windows';
    return /Linux/i.test(navigator.platform) ? 'linux' : 'macos';
  });

  const installCommand = getSSHInstallAndConnectCommand(platform);

  return (
    <aside
      className="ssh-invitation"
      aria-labelledby="ssh-invitation-title"
      style={{
        borderColor: theme.prompt,
        color: theme.text,
        backgroundColor: theme.background,
      }}
    >
      <h2 id="ssh-invitation-title" className="ssh-invitation-title" style={{ color: theme.prompt }}>
        SSH via Cloudflare Tunnel
      </h2>
      <p className="ssh-invitation-copy">Paste into a terminal with OpenSSH and cloudflared.</p>
      <pre className="ssh-command-preview" tabIndex={0} aria-label="SSH connect command">
        {SSH_CONNECT_COMMAND}
      </pre>
      <SSHCopyButton text={SSH_CONNECT_COMMAND} label="SSH command" buttonLabel="Copy connect command" theme={theme} />
      <div className="ssh-fingerprint">
        <span className="ssh-fingerprint-label">Host key fingerprint</span>
        <code>{access.fingerprint}</code>
        <span className="ssh-fingerprint-note">Compare it with SSH’s first-connection prompt before accepting.</span>
      </div>

      <details className="ssh-details">
        <summary>Install cloudflared or set up the short alias</summary>
        <div className="ssh-details-content">
          <label className="ssh-platform-label" htmlFor="ssh-platform">Platform</label>
          <select
            id="ssh-platform"
            className="ssh-platform-select"
            value={platform}
            onChange={event => setPlatform(event.target.value as SSHPlatform)}
            style={{ borderColor: theme.prompt, color: theme.text, backgroundColor: theme.background }}
          >
            <option value="macos">macOS · Homebrew</option>
            <option value="linux">Linux · Debian / Ubuntu</option>
            <option value="windows">Windows · WinGet</option>
          </select>

          {installCommand ? (
            <>
              {platform === 'linux' ? (
                <p>First add <a href="https://pkg.cloudflare.com/" target="_blank" rel="noopener noreferrer">Cloudflare’s APT repository</a>. This command uses sudo to refresh package lists and install cloudflared, then connects.</p>
              ) : (
                <p>With Homebrew installed, this command installs cloudflared and then connects.</p>
              )}
              <pre className="ssh-command-preview" tabIndex={0} aria-label="Install and connect command">
                {installCommand}
              </pre>
              <SSHCopyButton
                key={platform}
                text={installCommand}
                label="Install and connect command"
                buttonLabel="Copy install + connect"
                theme={theme}
                secondary
              />
            </>
          ) : (
            <>
              <p>Install cloudflared with WinGet. Open a new PowerShell window and paste the connect command above.</p>
              <pre className="ssh-command-preview" tabIndex={0} aria-label="WinGet install command">{WINDOWS_INSTALL}</pre>
              <SSHCopyButton text={WINDOWS_INSTALL} label="WinGet command" buttonLabel="Copy install command" theme={theme} secondary />
            </>
          )}
          <p>See <a href={CLOUDFLARED_DOWNLOADS_URL} target="_blank" rel="noopener noreferrer">Cloudflare downloads</a> for other platforms and installers.</p>

          <div className="ssh-alias-block">
            <p>To use <code>ssh javadevjt.tech</code>, add this block to <code>~/.ssh/config</code> before any matching wildcard.</p>
            <pre className="ssh-command-preview" tabIndex={0} aria-label="Optional SSH config block">{SSH_ALIAS_CONFIG}</pre>
            <SSHCopyButton
              text={SSH_ALIAS_CONFIG}
              pasteTarget="~/.ssh/config"
              label="SSH config block"
              buttonLabel="Copy alias block"
              theme={theme}
              secondary
            />
          </div>
        </div>
      </details>
    </aside>
  );
};

export default SSHInvitation;
