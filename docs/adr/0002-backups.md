# 0002. Database backups

- Status: Accepted (not yet implemented)
- Date: 2026-12-03

## Context

Production data was lost once already, when the old droplet was destroyed with no backups. The new host ([0001](0001-hosting.md)) is a free-tier VM that the provider can reclaim or disable without warning, so the database must survive the loss of the VM.

The database holds:

- Discord user to GGG account links, including OAuth access and refresh tokens (stored as plain `TEXT`).
- Guild configuration and character records.
- Wiki and passive-tree embeddings for `/chat`. These can be regenerated from the local wiki mirror, at the cost of Cohere API calls.

Losing up to one day of data is acceptable. At the design scale of 100 users, a day of loss means a few users link again. A week of loss would be a poor answer at that scale.

Two terms are used below. **RPO** (recovery point objective) is how much data a restore can lose. **RTO** (recovery time objective) is how long a restore takes.

## Decision

- **Method:** a nightly `pg_dump`. This gives an RPO of 24 hours.
- **Destination:** Backblaze B2 (10 GB free, no card required). It is a different vendor from the VM host, so one account problem cannot remove both the VM and the backups.
- **Retention:** a B2 lifecycle rule deletes dumps older than 14 days. This needs no cleanup code. It stays under the 10 GB free limit even when the dumps include embeddings (about 300 MB each).
- **Runner:** a systemd timer starts a short shell script. The script runs `pg_dump` and uploads with rclone. It runs separately from the bot process, so backups continue if the bot crashes.
- **Encryption:** rclone crypt encrypts dumps on the VM before upload. The dumps contain plain-text OAuth tokens, so a leaked B2 key must not expose them. The crypt password is also stored in a password manager. Without that copy, losing the VM would make every backup unreadable.
- **Restore path:** a `make db/restore-latest` target downloads the newest dump, decrypts it, and loads it into the local development database. This replaces the old `dev/import-user` target. Normal development use keeps the restore path tested.
- **Failure detection:** the script sends a heartbeat to the monitoring service when it succeeds, so a missed or failed backup raises an alert (see [0003](0003-monitoring.md)).

## Alternatives considered

- **Weekly dumps.** First considered because the app has very few real users. Rejected: nightly runs use the same script and almost the same storage, and an RPO of 24 hours fits the 100-user design better.
- **Continuous WAL archiving (pgBackRest, WAL-G).** This is the industry standard for self-hosted Postgres and gives an RPO of minutes. Rejected as overengineering: this data does not need better than 24 hours, and it adds setup and monitoring work.
- **Managed database with built-in point-in-time recovery.** This is what most companies use. Not applicable because the database runs on the VM ([0001](0001-hosting.md)).
- **Cloudflare R2.** Nearly the same as B2 (10 GB free, no egress fees), but it probably needs a card on file. Worth reconsidering if DNS moves to Cloudflare.
- **Oracle Object Storage.** 20 GB free, but in the same account as the VM, so one account problem would remove both.
- **AWS S3.** The free tier is 5 GB and ends after 12 months.
- **Pull dumps to a personal PC.** No new account, but it only runs when the PC is on.
- **cron instead of a systemd timer.** The same result in an older style. The bot already runs under systemd, so a timer is more consistent and logs to `journalctl`.
- **Scheduled GitHub Actions job.** No server setup, but GitHub disables scheduled workflows after 60 days with no repository activity. For a side project, backups could stop silently.
- **Go cron inside the bot.** Reuses the existing cron code, but backups would stop whenever the bot is down, and the bot binary would hold storage credentials.
- **restic.** A strong backup tool with encryption and deduplication. Its retention rules would duplicate the B2 lifecycle rule, and it is a new tool for backing up a single file.
- **`age` encryption with a public key on the VM.** The VM could not decrypt old dumps. The benefit is small, because an attacker on the VM can already read the live database. It also adds one more tool.
- **B2 server-side encryption only.** This protects against theft of B2's disks, not against a leaked B2 key.
- **Encrypt tokens at the application level.** This would protect the live database as well as the dumps. Deferred: it is a code change that fits a larger scale.
- **Automated weekly restore test on the VM.** This is the production pattern. Not chosen: the make target already tests restores as part of normal use, and an automated test needs alerting that does not exist yet.

## Consequences

- **Cost:** $0.
- **Credentials:** B2 credentials and the rclone crypt password live on the VM in `rclone.conf`. The crypt password must also be kept outside the VM.
- **Restore tests:** restores are tested only when `make db/restore-latest` is used. If it is not used for a long time, the restore path is not checked.
- **Tokens on the dev machine:** a restore puts real OAuth tokens on the development machine.
- **Storage:** dump size grows when `/chat` embeddings return. If the dumps come near the 10 GB free limit, the options are to shorten retention or to exclude the embedding tables, which can be regenerated.
