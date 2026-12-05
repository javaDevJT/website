# Daily deployment gate repair — October 8, 2026

## Failure

Scheduled production deployment run [37801492760](https://github.com/javaDevJT/website/actions/runs/37801492760) at `4e71d679a5e8cd62d41ddb1725f259002bf5bb76` failed in “Require successful daily CI for scheduled publication.” GitHub's Actions API request raised a transient DNS error (`getaddrinfo EAI_AGAIN api.github.com`). The deployment correctly stopped before build and publication. The same-commit scheduled CI run [37801518895](https://github.com/javaDevJT/website/actions/runs/37801518895), attempt 2, subsequently passed; it did not turn the already failed deployment into a publication.

## Repair

The deployment gate retries temporary DNS/socket errors and HTTP 500, 502, 503, and 504 responses within the existing 20-minute CI wait deadline, using bounded 20-second waits. It propagates permanent errors immediately. It still rejects failed matching CI and requires the deploy run and CI run to share the same repository, `main` branch, full commit SHA, and Detroit calendar day.

The deployment workflow also has a manual validation route on `main`. A manual deploy must find a successful same-day `workflow_dispatch` CI run for the identical repository, branch, and SHA. The workflow keeps both current-main checks and the vulnerability scan before publishing release tags. Manual validation does not emulate a schedule event.

The CI workflow runs the helper's Node tests using its already pinned `actions/github-script` runtime. The test cases cover transient recovery and exhaustion, immediate failure for permanent errors, same-commit identity, failed CI, Detroit-day boundaries, and manual-event identity and branch checks.

## Validation

- Local focused test command: `node --test .github/scripts/wait-for-daily-ci.test.cjs` — 11 tests passed after adding manual-event identity coverage.
- Workflow checks and a fresh Actions run at the repaired source: recorded after remote validation.

## Required pull request check policy (2026-12-05)

GitHub's default public-repository policy prevented `pull_request_target` from starting the `Renovate dependency CI` check required by `main`. The repository policy `Trusted actors for Renovate verification` (ID `24323`) applies to `.github/workflows/renovate-ci.yml`. It allows `push` and `pull_request_target` for `javaDevJT`, Renovate, Dependabot, and Quarterback CI. The workflow's existing repository and branch conditions still govern each job. [GitHub Actions event policy](https://docs.github.com/en/actions/reference/security/securely-using-pull_request_target#default-policy-for-pull_request_target)

For full CI on a pull request branch, dispatch `ci.yml` on that branch and verify that the run's head SHA matches the pull request. Main-branch image publication retains its existing CI and scan gates.

## Container scan storage (2026-12-05)

The website build check on `93911cf` exhausted the 16 GiB worker allocation while Trivy unpacked its vulnerability database. The vulnerability and Java databases measured about 1.8 GiB and 1.5 GiB unpacked. CI and deployment now reserve 24 GiB for the full image build and scans. The Dockerfile mounts the exact runtime filesystem read-only for the scan and puts the freshly downloaded databases in temporary storage that is removed before the scan layer is saved. The release still depends on a successful Trivy scan and the separate High/Critical vulnerability gate.

When the runner label changes in a pull request, dispatch `ci.yml` on the candidate branch to validate the new allocation. GitHub evaluates the `pull_request_target` workflow from the base branch.

The 24 GiB validation run completed the image build and Trivy scan. Grype then reported six High-severity OpenJDK findings in Temurin 25.0.4.1. The Dockerfile pins the Docker Official Image for the fixed Temurin 25.0.5.1 release. [Scan report](https://github.com/javaDevJT/website/actions/runs/47563252314/artifacts/15951945511) · [Temurin release](https://github.com/adoptium/temurin25-binaries/releases/tag/jdk-25.0.5.1%2B2)
- Publication or remaining blocker: recorded after the repaired-source deploy validation.
