# Runner job metrics

The terminal's `runner` command shows observed jobs completed in the last 24 hours, successes, failures, recorded job minutes, and mean and 95th-percentile time to start. Timing metrics use the jobs that have usable timestamps. A null queue time means no queue samples were available. The browser marks a snapshot stale after three minutes without a fresh report.

## Data flow

The runner controller initiates an outbound HTTPS request carrying only the aggregate. The website validates the client certificate and snapshot, then holds the latest snapshot in memory. The public route `GET /api/runner-stats/stream` emits that typed snapshot as a server-sent event about every 15 seconds. It emits `waiting` until the first accepted submission. It supports up to 64 concurrent streams and closes them after five minutes so browsers periodically reconnect. The checked-in Nginx configuration also limits connections per source address and disables buffering for this route.

The public route serves these fields.

| Field | Meaning |
| --- | --- |
| `reportedAt` | Collector's UTC snapshot time |
| `windowHours` | Rolling window, fixed at 24 |
| `jobsCompleted` | Observed completions in the window |
| `jobsSucceeded`, `jobsFailed` | Observed success and failure conclusions |
| `jobSeconds` | Sum of recorded job durations in seconds |
| `meanQueueSeconds`, `p95QueueSeconds` | Queue-to-start measurements in seconds, or null |

## Deployment

The intake is disabled by default. When enabled, it starts a separate HTTPS listener with a single write route, `POST /snapshot`. It requires a client certificate issued by the configured collector CA. Each submission must use the header `Content-Type: application/json`, have a content length of 1–512 bytes, and contain exactly the fields above. The website rejects invalid timestamps and counts, duplicate or unknown fields, and replayed or out-of-order samples.

| Website environment variable | Value |
| --- | --- |
| `WEBSITE_RUNNER_STATS_INTAKE_ENABLED` | `true` |
| `WEBSITE_RUNNER_STATS_INTAKE_ADDRESS` | Bind address, default `127.0.0.1` |
| `WEBSITE_RUNNER_STATS_INTAKE_PORT` | Private TLS port, default `8444` |
| `WEBSITE_RUNNER_STATS_INTAKE_TLS_CERTIFICATE` | Mounted PEM server certificate path |
| `WEBSITE_RUNNER_STATS_INTAKE_TLS_KEY` | Mounted PEM server key path |
| `WEBSITE_RUNNER_STATS_INTAKE_TLS_COLLECTOR_CA` | Mounted PEM CA certificate that validates the collector |

Publish the intake port solely on a private interface reachable by the collector and configure its firewall accordingly. The web proxy points to the existing public website listener. Give the website its own TLS certificate and key and the dedicated collector CA's public certificate. Keep the collector client key in the controller. Mount the website's TLS files with read-only access for the website UID.

On the release candidate, verify that an external client can read the event stream and that requests to the write route on the public origin fail. From the collector network, confirm an uncertified connection fails, a certified client can send the schema above, and invalid or repeated samples fail. Stop submissions in a test window to confirm the page shows a stale status. Disable the intake and stop the publisher to withdraw the stream data on rollback.
