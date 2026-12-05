title: Discord Option Tailer
type: Finance / Automation
year: 2026
technologies: Python, Discord Gateway, SQLite, Docker, Robinhood API, OpenTelemetry

# Discord Option Tailer

## Deterministic Signal Review with a Guarded Broker Relay

Discord Option Tailer watches configured Discord channels for options alerts. It handles literal entries, bounded status updates, and verified position attribution with deterministic rules. Other formats can use optional contextual evaluation. A local dashboard and SQLite ledger track review state and position history. New Docker volumes start in Shadow mode for review. Live mode can place real Robinhood orders after the operator enables it.

[GitHub](https://github.com/javaDevJT/discord-option-tailer)
