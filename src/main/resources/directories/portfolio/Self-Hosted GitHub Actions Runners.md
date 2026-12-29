title: Self-Hosted GitHub Actions Runners
type: CI Infrastructure / SRE
year: 2026
technologies: GitHub Actions, TrueNAS

# Self-Hosted GitHub Actions Runners

I built a self-hosted GitHub Actions runner fleet on TrueNAS that provisions short-lived workers for CI jobs and drains active work before rolling out controller updates.

Type `runner` in this terminal to see live fleet statistics, or `runner --tour` to follow a job from queue to cleanup.
