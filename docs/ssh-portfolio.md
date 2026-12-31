# Guest SSH portfolio

The SSH app is a separate, anonymous presentation of the portfolio. It is disabled on the website until a verified host fingerprint is configured. Building the branch does not create a Cloudflare route.

## Connecting after activation

The website offers a copy button both in the welcome area and in the result of typing `ssh`. Use OpenSSH and [cloudflared](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/downloads/) in your own terminal. Optional setup commands install cloudflared and connect on macOS with Homebrew or Debian/Ubuntu with [Cloudflare's APT repository](https://pkg.cloudflare.com/) already configured. On Windows, use the separate WinGet install command, then open a fresh PowerShell window and paste the connection command. The page never runs an installer. If the browser denies clipboard access, the button selects the command for manual copying.

```sh
ssh -o "ProxyCommand=cloudflared access ssh --hostname ssh.javadevjt.tech" guest@javadevjt.tech
```

Compare the Ed25519 fingerprint with the one on the HTTPS website before accepting the first prompt. Stop if it differs. No account, password or user key is needed. For the short form, merge the following into your OpenSSH client config (usually `~/.ssh/config`) before any conflicting wildcard. The website can also copy this block.

```sshconfig
Host javadevjt.tech
  HostName javadevjt.tech
  User guest
  ProxyCommand cloudflared access ssh --hostname ssh.javadevjt.tech
```

Then use `ssh javadevjt.tech`. The connection uses the [Cloudflare SSH WebSocket transport](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/routing-to-tunnel/protocols/) for the SSH subdomain. The main site's HTTPS service is unchanged. A bare SSH client without the proxy configuration cannot connect on port 22 through a standard tunnel.

- Try `about`, `ls`, `portfolio --filter Java`, `blog`, `resume`, `theme amber` or `help`. The PDF command prints a public link.
- Use Tab for completion, the arrow keys for editing and history, PgUp/PgDn to read long pages and Ctrl+D to exit. Each session owns its virtual directory and command history.
- `runner` opens the live console. Tab and Shift+Tab move between Activity, Queue, History, Records, Tour and Brief. Arrow keys explore the selected view. Space controls replay in Activity. Press q or Escape to go back.
- With the alias installed, `ssh javadevjt.tech runner --brief` prints one snapshot. `ssh -t javadevjt.tech runner --queue` stays live. Old snapshots show their age or a stale label. The enhanced views need the newer website and publisher report format. Older reports still provide basic totals and wait times.

## Trust boundaries

Only the dedicated connector and the guest app share a network namespace. The app binds IPv4 loopback on 2222 for SSH and 8081 for a single HTTP version check. The [Compose template](../ssh/compose.example.yaml) publishes no host ports and gives each process its own read-only file mount. Neither process needs a Docker socket, host networking, runner credentials or the private metrics intake. Do not route this hostname to the host SSH daemon.

The [ordered tunnel rules](../ssh/ingress.example.yaml) send only `/healthz` to HTTP and the root path to SSH. Other paths and hosts return 404. The health handler accepts GET and ignores query parameters, including the observer's timestamp. It opens a guest session against its own listener, pins its own public host key and checks the exact response to `whoami` within two seconds. Requests share that result for three seconds. Success returns only the image's 40-character source revision in the body and `X-Release-Version`. A missing revision or failed SSH check returns 503. No command or address comes from the request. The check exercises the connector and the local SSH application, so still verify the external WebSocket SSH route separately.

The Go SSH server implements a single virtual session with an in-process Bubble Tea terminal. Anonymous guests have no OS account. The server rejects forwarding, other channels, environment changes, SFTP, X11 and agent requests. Exec requests go through the same portfolio dispatcher as interactive input. There is no subprocess, host PTY or host file browser. Input, dimensions and output are bounded. The service allows 32 concurrent connections, a burst of 16 new connections and four per second thereafter. Setup has a 12-second deadline. Interactive input times out after five minutes idle and connections last at most 30 minutes. Limits apply globally because the origin sees the connector address.

The app makes GET requests to fixed HTTPS paths on `javadevjt.tech` for public content. Redirects are disabled. One shared `/api/runner-stats/stream` reader accepts validated aggregate reports. The SSH service cannot publish statistics. It has no private management endpoint. Exclude the host key and tunnel token from source control, container layers, build logs and public responses.

## Verification

From the repository root, run `./mvnw clean verify` on JDK 25 with Node and npm installed. This runs the website build and tests. For the SSH service, install the Go version in [go.mod](../ssh/go.mod), a C compiler for race testing, and the OpenSSH client.

```sh
cd ssh
go mod verify
go vet ./...
go test -race ./...
CHECK_PUBLIC_WEBSITE=1 go test -count=1 -run '^TestPublicWebsite$' .
```

The default tests use local endpoints, an ephemeral host key and synthetic data. The optional last command reads the live public website using a loopback SSH test server. It needs a current public report. [CI](../.github/workflows/ci.yml) builds and scans the website and [SSH image](../ssh/Dockerfile) in separate jobs. Each worker shares its 24 GiB job volume with BuildKit, so combining both builds can exhaust the volume during a snapshot copy. Keep the website's disk cache scoped to its own job. Production publication happens in the [trusted deployment workflow](../.github/workflows/deploy.yml).

The [website build](../Dockerfile) mounts the Java and frontend sources for one verification step. Maven runs `npm ci` and the frontend build during `generate-resources`. Keep the source stamp, tests, packaged telemetry check and npm audit in that step. Writes under the source mounts disappear when it finishes. The JAR remains in `/app/target`, and the JDK stage reads that exact JAR to link the runtime without copying the Maven and Node workspace.

## Publication and receipts

The deployment workflow uses two jobs for the same tested main revision. Each job builds its own context, scans the candidate digest, rechecks main, publishes its own tags and emits one digest marker. The [receipt workflow](../.github/workflows/quarterback-build-receipt.yml) verifies the successful deployment run before signing. With both publishers enabled, the repository variable `QB_IMAGE_TARGETS_JSON` should contain the following entries.

```json
[
  {"imageRepository":"javadevjt/website","publisherJobName":"Build and Push Docker Image"},
  {"imageRepository":"javadevjt/website-ssh","publisherJobName":"Build and Push SSH Portfolio Image"}
]
```

When transitioning from a single publisher, let older website-only receipts finish first. Confirm both exact job names and their digest markers on the new trusted run before enabling the second target. If the signer has already run, use its manual dispatch with the same successful deployment run ID and attempt. Verify both persisted receipts match that run, source and the respective GHCR digests. A failed publisher prevents automatic signing of the run. The signing workflow does not create a deployment mapping or publish a DNS route.

Run `node --test scripts/portable-build-receipt.test.mjs` from the repository root for an offline check using synthetic job records and an ephemeral signing key.

## Operator activation

Production DNS, traffic routing and release are separate operations. Obtain the owner's approval before activating them.

1. Use the verified SSH receipt to select `ghcr.io/javadevjt/website-ssh@sha256:…` and record its immutable digest and source revision. Verify the connector image digest against Cloudflare's release. Use those full digest references for `PORTFOLIO_IMAGE` and `CLOUDFLARED_IMAGE`. Keep SSH out of the website and runner deployment mappings.
2. Generate an Ed25519 host key once in protected storage outside the worktree. Use `ssh-keygen -t ed25519 -N '' -f /protected/ssh_host_ed25519_key` only for a new key. Record the SHA256 field of `ssh-keygen -lf /protected/ssh_host_ed25519_key.pub -E sha256`. Back up the key privately. Preserve it across restarts.
3. Prepare a dedicated remotely managed Cloudflare Tunnel with a connector token in a separate file. Use a connector version supporting [the token file option](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/configure-tunnels/cloudflared-parameters/run-parameters/). Set `SSH_HOST_KEY_FILE` and `TUNNEL_TOKEN_FILE` to their absolute host paths. Each file should be owned by UID 65532, mode 0400. Only the connector gets the tunnel token. Review `docker compose -f ssh/compose.example.yaml config` and deploy both services as a unit. Restrict network egress to DNS, Cloudflare Tunnel transport and the public website. Verify private management networks are unreachable from this namespace.
4. Apply the ordered ingress rules above to the dedicated remotely managed tunnel. Validate the sample with `cloudflared tunnel --config ssh/ingress.example.yaml ingress validate`. Verify ownership of any existing record or route for `ssh.javadevjt.tech` before publishing a proxied tunnel CNAME. Do not add an origin A/AAAA record, inbound port mapping, wildcard, broad Access bypass or residential address. Review any matching Access policies. This is an intentionally public portfolio. A login policy will prompt visitors and changes the guest experience.
5. Confirm `https://ssh.javadevjt.tech/healthz` serves the exact signed source from the running immutable image. Enroll the separate app paused in Quarterback, selecting only service `portfolio` with its own image repository. Allow the exact HTTPS origin and use that health URL as the routed smoke URL. Verify observer reachability and establish a verified baseline before allowing upgrades. The connector stays pinned and unmanaged. Verify its reconnection after each app recreation.
6. From outside the network, run the documented copy command, compare the host fingerprint with the protected record and verify interactive commands, resizing, live reports, exit and one-shot output. Verify denial of forwarding and SFTP, no exposed host listener and continued normal HTTPS service. Confirm restart preserves the fingerprint. Only then set `WEBSITE_SSH_FINGERPRINT` for the website to the canonical public value (`SHA256:` followed by 43 unpadded Base64 characters). Verify `GET /api/content/ssh` and copy from a fresh page.
7. To withdraw access, disable the dedicated hostname or connector and clear the website setting. Clearing the setting alone only hides the invitation. Restore a previously verified digest with its existing key if rolling back. For a compromised key, keep the route offline during replacement and publish the verified new fingerprint before asking clients to trust it.
