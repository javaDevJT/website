export interface SSHAccessStatus {
  enabled: boolean;
  fingerprint: string;
}

export type SSHPlatform = 'macos' | 'linux' | 'windows';

const CANONICAL_SSH_FINGERPRINT = /^SHA256:[A-Za-z0-9+/]{42}[AEIMQUYcgkosw048]$/;

export const SSH_CONNECT_COMMAND = 'ssh -o "ProxyCommand=cloudflared access ssh --hostname ssh.javadevjt.tech" guest@javadevjt.tech';

export const SSH_ALIAS_CONFIG = `Host javadevjt.tech
  HostName javadevjt.tech
  User guest
  ProxyCommand cloudflared access ssh --hostname ssh.javadevjt.tech`;

export const CLOUDFLARED_DOWNLOADS_URL = 'https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/downloads/';

export function parseSSHAccessStatus(value: unknown): SSHAccessStatus {
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    return { enabled: false, fingerprint: '' };
  }

  const response = value as Record<string, unknown>;
  const fingerprint = typeof response.fingerprint === 'string' ? response.fingerprint.trim() : '';
  const enabled = response.enabled === true && CANONICAL_SSH_FINGERPRINT.test(fingerprint);
  return { enabled, fingerprint: enabled ? fingerprint : '' };
}

export function getSSHManual(status: SSHAccessStatus | null): string {
  if (!status?.enabled) {
    return 'SSH access is currently unavailable. Try again later.';
  }

  return `SSH(1)

NAME
    ssh - connect to the portfolio through Cloudflare Tunnel

SYNOPSIS
    ${SSH_CONNECT_COMMAND}

DESCRIPTION
    Run this command in your own terminal. This web terminal cannot open a local SSH session.
    On first connection, compare the host key fingerprint before accepting it.

HOST KEY FINGERPRINT
    ${status.fingerprint}`;
}

export function getSSHHelpEntry(status: SSHAccessStatus | null): string {
  return status?.enabled ? '  ssh         - Connect to the portfolio through Cloudflare Tunnel (man ssh)' : '';
}

export function shouldSuggestTerminalCommand(commandName: string, status: SSHAccessStatus | null): boolean {
  return commandName !== 'ssh' || Boolean(status?.enabled);
}

export function getSSHInstallAndConnectCommand(platform: SSHPlatform): string | null {
  if (platform === 'macos') {
    return `brew install cloudflared && ${SSH_CONNECT_COMMAND}`;
  }
  if (platform === 'linux') {
    return `sudo apt-get update && sudo apt-get install cloudflared && ${SSH_CONNECT_COMMAND}`;
  }
  return null;
}

export const WINDOWS_INSTALL = 'winget install --exact --id Cloudflare.cloudflared --source winget';
