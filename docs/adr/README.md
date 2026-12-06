# Architecture Decision Records

This folder records the main infrastructure and design decisions for Poe Herald, and the reasons behind them.

Each record (ADR) covers one topic: the context, the decision, the alternatives that were rejected, and the consequences. Records are append-only. When a decision changes, a new ADR supersedes the old one, so the history of the reasoning stays visible.

## Project context

Poe Herald is a Discord bot for a small group of friends, built partly as a portfolio piece. In practice it has very few users. The infrastructure is designed as if it served about 10 servers and 100 users ("Tier 1"): the hardware needs are the same as for 1 user, but reliability and operations are treated seriously. The guiding rule is to avoid overengineering: pick the simplest option that would still be a defensible answer at that scale.

## Index

| # | Title | Status |
|---|---|---|
| [0001](0001-hosting.md) | Hosting and database location | Accepted |
| [0002](0002-backups.md) | Database backups | Accepted |
| [0003](0003-monitoring.md) | Uptime and backup monitoring | Accepted |
| [0004](0004-error-reporting.md) | Error reporting | Accepted |
| [0005](0005-oauth-token-lifecycle.md) | GGG OAuth token lifecycle | Accepted |
| [0006](0006-chat-v2-architecture.md) | Chat v2: grounding, tool loop, and build order | Accepted |
| [0007](0007-chat-v2-step-1.md) | Chat v2 step 1: wiki format, model provider, and follow-ups | Accepted |

## Template

```markdown
# NNNN. Title

- Status: Proposed | Accepted | Superseded by NNNN
- Date: YYYY-MM-DD

## Context
## Decision
## Alternatives considered
## Consequences
```
