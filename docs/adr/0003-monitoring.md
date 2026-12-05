# 0003. Uptime and backup monitoring

- Status: Accepted (deep health check implemented; Better Stack setup pending)
- Date: 2026-12-03

## Context

The bot runs on a single free-tier VM ([0001](0001-hosting.md)) and backs up nightly with a systemd timer ([0002](0002-backups.md)). Nothing tells the owner when either one fails. Before this decision, an outage was found only when a user reported it.

Two different things need to be watched, and each needs a different pattern:

- **Is the bot up?** A **pull** check: an outside service sends a request to the bot on a schedule. This tests the whole path that users depend on (DNS, Caddy, TLS, the bot process). It cannot see background jobs.
- **Did the backup run?** A **push** check (heartbeat, or "dead man's switch"): the job pings the monitor when it succeeds, and the monitor alerts when a ping is late. A pull check cannot see a job that silently did not run.

The monitor must run outside the VM. A monitor on the same machine goes down with it.

The current `/healthcheck` endpoint is shallow. It returns `"available"` whenever the process answers HTTP, even if Postgres is down or the Discord gateway is disconnected. Both of those failures leave the bot broken for users while a shallow check still passes.

## Decision

**Tool:** Better Stack, free tier (10 HTTP monitors and 10 heartbeats). One account covers both patterns.

- One HTTP monitor on `https://bot.poe-herald.com/healthcheck`.
- One heartbeat that the backup script pings after a successful upload.
- Use a confirmation period, so a short reconnect does not raise an alert.

**Health check:** make `/healthcheck` deep.

- Ping Postgres with a 2-second timeout.
- Check the discordgo session's `DataReady` flag (true while the gateway is connected).
- Return `200` when both pass. Return `503` with JSON that names the failed check when either fails.
- Keep the `version` field. `scripts/deploy.sh` uses it to confirm a release, and a deploy whose new binary cannot reach the database now rolls back.

**Alerts:** email only.

## Alternatives considered

**Monitoring tool**

- **UptimeRobot + healthchecks.io.** Each is the most common free tool for its pattern, and both have long-stable free tiers. Rejected only because it means two accounts and two alert setups. This is the fallback if Better Stack's free tier changes.
- **healthchecks.io only, with the bot pushing a heartbeat.** One account, but it misses DNS, Caddy, and TLS failures, which are the first failures that users see.
- **Uptime Kuma (self-hosted).** It would need a second machine outside the VM.
- **Industry tools (Datadog, Pingdom, Checkly, Prometheus with Alertmanager).** Built for teams and many services. More than this project needs.

**Health check depth**

- **Keep it shallow.** No code change, but it misses the database and gateway failures.
- **Separate liveness and readiness endpoints** (`/livez` shallow, `/readyz` deep). This is the industry-standard split. An orchestrator such as Kubernetes restarts a process when liveness fails, so liveness must stay shallow: if it checked the database, a short database problem would restart every instance at once. This project has no orchestrator, and its only consumers (the monitor and the deploy script) both benefit from the deep check. **Revisit if the bot moves to a platform that restarts on failed health checks.**
- **Shallow endpoint plus a heartbeat pushed from the bot while the gateway is connected.** This splits health logic across two mechanisms and uses a heartbeat slot for something a single HTTP check already covers.

**Alert channel**

- **Better Stack mobile app push with email as a backup.** Faster, and the closest to the industry "page" pattern. Rejected: email is checked often enough for a bot at this scale, and neither alert is an emergency that needs a response within minutes.
- **A private Discord channel (webhook).** One place for all bot problems, but alerts fail during Discord outages, and Better Stack's free-tier support for Discord was not verified.

## Consequences

- **Cost:** $0.
- **Coverage:** an outage of the VM, the process, the HTTP path, Postgres, or the gateway raises an alert. So does a missed backup.
- **Slow gateway detection:** discordgo sets `DataReady` to true again after each heartbeat it sends, and sets it to false only after a read error or about 5 missed heartbeat ACKs. A silently stalled gateway connection can pass the check for a few minutes. This is accepted: the confirmation period already allows minutes of delay. If it becomes a problem, also check the age of `LastHeartbeatAck`.
- **Discord outages:** an outage at Discord also raises an alert, even though it cannot be fixed. This is rare, and "the bot is down" is still true.
- **Response time:** with email only, response time depends on how often email is checked. This is acceptable for a bot with very few users. At a larger scale, add push or paging for "bot down".
- **Code change:** a small change to `cmd/api.go`: the healthcheck handler needs access to the database pool and the Discord session.
