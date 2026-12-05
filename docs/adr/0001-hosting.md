# 0001. Hosting and database location

- Status: Accepted (not yet implemented)
- Date: 2026-12-03

## Context

The bot needs a host that:

- **Stays on all the time.** The bot holds a persistent Discord gateway connection and runs scheduled jobs. Free tiers that sleep when idle (Render free, Cloud Run, most serverless platforms) do not work.
- **Serves public HTTPS.** The GGG OAuth flow redirects to `bot.poe-herald.com`, so the host needs a stable address and a TLS certificate.
- **Runs Postgres with pgvector.**

The bot previously ran on a DigitalOcean droplet (about $6/month). The droplet was destroyed while the bot was paused, and all production data, including linked accounts, was lost. Cost matters: the bot has very few real users, so paying every month for an idle bot is hard to justify.

The existing deployment tooling (`remote/bot.service`, `remote/Caddyfile`, `scripts/deploy.sh`) assumes a single Linux VM with systemd, Caddy, and local Postgres.

## Decision

**Host:** Oracle Cloud Always Free, Ampere A1 (ARM) VM, with the account upgraded to Pay As You Go (PAYG) and a $1 budget alert.

- Always Free resources stay free on a PAYG account. The upgrade is reported to stop idle reclamation and to improve access to A1 capacity.
- Choose a less popular home region at signup. The home region cannot be changed later. Always Free resources can only be created in the home region, and popular regions often have no free A1 capacity ("Out of host capacity"). The extra latency does not matter: users talk to Discord, not to the VM.

**Fallback:** if Oracle signup fails or no A1 capacity is available, use a DigitalOcean droplet with 1 GB RAM (about $6/month).

**Database:** Postgres runs on the same VM as the bot, as it did on the droplet. Off-box backups ([0002](0002-backups.md)) cover the risk of losing the VM.

## Alternatives considered

- **Google Cloud e2-micro (free).** 1 GB RAM is tight for Go and Postgres together, so the database would have to move to a managed service. Egress over 1 GB/month is billed. More moving parts for less capacity than Oracle.
- **DigitalOcean droplet (about $6/month).** The least work: all existing scripts run unchanged, and there is no risk of idle reclamation or free-tier policy changes. Rejected as the first choice only because of cost. Kept as the fallback.
- **Other paid VPS (Hetzner and similar).** More RAM per dollar than DigitalOcean, but the bot does not need more RAM, and it is still a monthly cost.
- **Home machine + Cloudflare Tunnel.** Free, but uptime depends on a personal PC staying on.
- **Fly.io, Railway, and similar PaaS.** The easiest deploys, but no lasting free tier for an always-on process.
- **Rewrite to Discord HTTP interactions (serverless).** This would allow sleeping hosts, but it is a large rewrite for no user benefit.
- **Managed Postgres (Neon, Supabase free tiers).** The database would survive a VM loss. Rejected: a small storage limit (the wiki embeddings for `/chat` could come near it), cold starts after idle (Neon), project pausing after 7 days with no activity (Supabase), and one more external dependency. Backups handle VM loss more simply.

## Consequences

- **Cost:** $0, with a card on file at Oracle.
- **Known Oracle risks**, mostly from community reports:
  - Idle Always Free VMs can be reclaimed (95th-percentile CPU below 20% over 7 days). A low-traffic bot looks idle. PAYG is reported to prevent this.
  - Oracle has changed free-tier limits before. In 2026, users reported A1 instances disabled with no grace period when new limits were enforced.
  - Signup often rejects cards (virtual and prepaid cards are not accepted).
  
  Because the VM can disappear without warning, off-box backups must be working before real users link accounts.
- **ARM:** the build must target `linux/arm64`. The `Makefile` and `scripts/deploy.sh` currently assume amd64.
- **Setup script changes:** `remote/setup/01.sh` needs these changes for Oracle:
  - Download the arm64 `migrate` binary.
  - Use the default `ubuntu` login user instead of root.
  - Open ports 80/443 in Oracle's preinstalled iptables rules and in the VCN security list, not only in `ufw`.
- **Unchanged:** systemd auto-restart (`Restart=on-failure`) and migrations on deploy (`scripts/deploy.sh` runs `migrate up` before the binary swap) carry over as they are.
