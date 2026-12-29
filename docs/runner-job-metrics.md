# Runner job metrics

The terminal's `runner` command shows observed job completions, outcomes, recorded job minutes, and mean and 95th-percentile time to start. The browser marks a snapshot stale after three minutes without a fresh report. Run `man runner` for help, use Shift+Tab from the prompt to focus the console, and press Escape to return. Running another view replaces the previous panel and reuses the connection. Run `clear` to disconnect.

| Command | What it shows |
| --- | --- |
| `runner` or `runner --activity` | A rolling day in 24 hourly intervals. Select an hour or replay all 24. The summary always covers the full window. |
| `runner --queue` | Choose a threshold to see the share of measured starts at or below it. Jobs missing queue timing stay out of the denominator. |
| `runner --history` | Up to 30 UTC calendar days of completions. Compare today's progress with the previous week's complete days. |
| `runner --records` | Busiest day, fastest daily median queue time, and longest success streak within one UTC day. Only complete days qualify. |
| `runner --tour` | An illustrated walkthrough of a job on a short-lived worker, including the rollout drain. |
| `runner --brief` | Compact totals, outcome breakdown and queue timing. Other includes completions outside the success and failure counts. |

The latest report anchors the rolling window. Calendar summaries use UTC midnight boundaries. Today is always partial. A new collector can publish current statistics before it has a full day of history. An incomplete day is ineligible for records even when some jobs were observed.

Peak parallelism counts the greatest number of overlapping measured execution intervals among jobs completed in the window. Estimated time saved is the sum of those durations minus the time covered by their union. For example, two simultaneous ten-minute jobs contribute 20 job minutes and ten minutes of overlap. This describes observed parallel work. It cannot predict a specific workflow's runtime on a single worker.

## Data flow

The runner controller initiates an outbound HTTPS request carrying only the aggregate. The website validates the client certificate and snapshot, then holds the latest snapshot in memory. The public route `GET /api/runner-stats/stream` emits that typed snapshot as a server-sent event about every 15 seconds. It emits `waiting` until the first accepted submission. It supports up to 64 concurrent streams and closes them after five minutes so browsers periodically reconnect. The checked-in Nginx configuration also limits connections per source address and disables buffering for this route.

The public route serves these base fields with both publisher versions.

| Field | Meaning |
| --- | --- |
| `reportedAt` | Collector's UTC snapshot time |
| `windowHours` | Rolling window, fixed at 24 |
| `jobsCompleted` | Observed completions in the window |
| `jobsSucceeded`, `jobsFailed` | Observed success and failure conclusions |
| `jobSeconds` | Sum of recorded job durations in seconds |
| `meanQueueSeconds`, `p95QueueSeconds` | Queue-to-start measurements in seconds, or null |

The extended publisher adds one strictly validated `insights` object. The website also accepts the original eight-field snapshot, leaving new charts unavailable until the publisher upgrades. Neither service infers hourly counts by subtracting consecutive rolling totals.

| Field | Meaning |
| --- | --- |
| `hourlyJobs` | 24 counts from oldest to newest, summing to `jobsCompleted` |
| `queueBuckets` | Eight counts with inclusive upper limits of 10, 30, 60, 300, 900, 3600 and 7200 seconds, then the remaining longer waits |
| `peakParallelism`, `overlapSeconds`, `timedJobs` | Peak concurrent executions, estimated time saved and number of valid execution durations |
| `days` | One to 30 consecutive daily summaries ending on the report's UTC date. Each contains `date`, `jobsCompleted`, nullable `medianQueueSeconds`, `successStreak` and `complete`. |

No raw jobs, repository labels, logs, infrastructure utilization or runner identities are sent. The website stores no per-visitor history. Replay, threshold selection and navigation operate entirely on the aggregate in the browser.

## Deployment

Roll out the website before the extended publisher. For rollback, revert the publisher first. The intake is disabled by default. When enabled, it starts a separate HTTPS listener with a single write route, `POST /snapshot`. It requires a client certificate issued by the configured collector CA. Each submission must use `Content-Type: application/json` with a positive content length, at most 512 bytes for the original payload or 8192 bytes for the extended payload. The website rejects invalid timestamps and counts, duplicate or unknown fields at every level, and replayed or out-of-order samples.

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
