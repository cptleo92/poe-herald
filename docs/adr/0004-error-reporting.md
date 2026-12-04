# 0004. Error reporting

- Status: Accepted (not yet implemented)
- Date: 2026-12-03

## Context

The bot logs with the standard `log` package (about 50 `log.Println` and `log.Printf` calls) to journald. Logs have no levels, so error lines cannot be told apart from informational lines. Errors are found only when someone reads the logs over SSH (`make prod/logs`), which usually happens after a user reports a problem.

The bot also has no panic recovery. discordgo runs each event handler in its own goroutine, and in Go an unrecovered panic in any goroutine ends the whole process. One bug in one slash command (a nil pointer, for example) takes the bot down for every user until systemd restarts it.

Monitoring ([0003](0003-monitoring.md)) covers "the bot is down". It does not cover "the bot is up, but a command fails".

There are three kinds of telemetry to consider:

- **Logs:** an ordered record of what happened.
- **Error tracking:** each error is captured with its stack trace and grouped with identical errors into one issue with a count. An alert is sent when a new issue appears, not on every occurrence.
- **Metrics:** numbers over time. Out of scope at this scale.

## Decision

1. **Move the bot process to `log/slog`.** This is the standard-library structured logger (Go 1.21+). It has levels and key-value fields, for example `slog.Error("refresh failed", "user", id, "err", err)`. The CLI tools (`cmd/rag`, `cmd/rag_search`, `cmd/tools/*`) stay on `log`, because only the long-running bot process needs error routing.
2. **Send errors to Sentry (free tier).** Use the Sentry Go SDK with its `slog` integration, so `slog.Error` calls create Sentry events. Sentry emails when a new issue appears, which matches the email-only alert channel in [0003](0003-monitoring.md). Logs still go to journald.
3. **Recover panics in interaction handlers.** Wrap the interaction dispatch in a `recover()`. A panic in a command is logged at `Error` level with its stack trace, reported to Sentry, and answered with a short "something went wrong" reply. The process stays up.

## Alternatives considered

- **Keep journald only.** No work, but errors are still found only after a user complains.
- **`slog` plus a Discord webhook for `Error` level.** No new account. It has no grouping, so an error in a loop sends many posts and hits Discord's webhook rate limits. Adding deduplication and rate limiting means building a small error tracker by hand.
- **`slog` plus Better Stack Logs.** The same account as monitoring. It needs a log shipping agent (such as Vector) on the VM, and alerts on log queries are weaker than real error grouping.
- **Industry setups** (an error tracker plus a log platform such as Datadog, Loki, or Elastic, with paging on error-rate spikes). Correct at team scale. A log platform is more than one VM needs.

## Consequences

- **Cost:** $0 on Sentry's free tier, which has a monthly error quota and one user.
- **Data leaves the server:** error events go to Sentry. Never put OAuth tokens in error messages or log fields. Error context can include Discord IDs and GGG account names.
- **Migration size:** moving the bot's `log` calls to `slog` touches many files. The change is mechanical, but each call needs a level chosen for it.
- **Panic recovery:** panics in interaction handlers no longer crash the bot. Panics in other goroutines (cron jobs, the OAuth flow goroutine) still do, unless those goroutines are wrapped as well. systemd restarts the process in that case.
- **New dependency:** the Sentry SDK. Its DSN goes in the production env file.
