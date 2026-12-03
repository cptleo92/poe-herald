# Poe Herald

A Discord bot that links Path of Exile accounts via OAuth and exposes slash commands. Built with Go.

_This product isn't affiliated with or endorsed by Grinding Gear Games in any way._

## How To Use

A bot invite link will be provided for public usage once the first major version is released!

### Linking

Run **`/link-account`** (in a server or in a DM with the bot). The bot replies with an OAuth link where you verify your GGG account and permissions. When that succeeds, you get a DM confirmation. Then run **`/link-character`** and pick a character from your account for tracking (up to two characters; linking a third starts a swap flow).

### Slash commands

| Command | Where | What it does |
| -------- | ----- | ------------- |
| `/link-account` | Anywhere | Starts OAuth to link your Path of Exile account. Run it again if your link expires. |
| `/link-character` | Anywhere | Opens a menu to link a league character for the daily leaderboard. Requires a linked account first. |
| `/remove-character` | Anywhere | Ephemeral menu to unlink one of your tracked characters. |
| `/set-channel` | Server only, needs Manage Server | Pick the guild text channel where the bot posts announcements (link celebrations, milestones, etc.). |

## Development

There are two bots. **Local** runs the *Poe Herald Dev* Discord app against your local Postgres, and its slash commands only appear in your test server (`DEV_GUILD_ID`). **Prod** runs the real bot on the droplet against the prod database, with global commands. They use different tokens, so both can run at the same time.

| | Local | Prod |
|---|---|---|
| Config | `.env` (see `.env.example`) | `remote/.env` → `~/poe-herald.env` |
| Discord app | Poe Herald Dev | Poe Herald |
| Commands | `DEV_GUILD_ID` server only | Global |
| Database | local Postgres 18 + pgvector | Postgres on the droplet |
| Account linking | `make dev/import-user ID=…` | `/link-account` (OAuth) |

### Daily loop

```sh
make db/migrate      # once, and after adding migrations
make dev             # hot-reloading dev bot; try commands in your test server
make test            # same checks CI runs
go run ./cmd/rag_search -query "how does armour work"   # inspect what the wiki index returns
```

### Wiki index and `/chat`

`/chat` is not on `main`. The first version is kept on the `chat-v1-archive` branch. The data tools it needs are still here:

```sh
go run ./cmd/rag download -game poe1   # mirror wiki text to data/wiki_raw/ (gitignored)
go run ./cmd/rag ingest -game poe1     # chunk, embed (Cohere), and store in Postgres
go run ./cmd/tools/seed_passives passives.json   # load passive tree nodes
```

These need `CONTACT_EMAIL`, and `ingest` also needs `COHERE_API_KEY`.

### Shipping

Once CI deploys are set up (see One-time setup), push or merge to `main`. GitHub Actions runs vet and tests, builds, uploads the binary, runs migrations, restarts the service, and waits until `/healthcheck` reports the new commit. Use **Actions → ci → Run workflow** to redeploy without a new commit.

| Target | What it does |
|---|---|
| `make prod/status` | Health check and systemd status |
| `make prod/logs` | Tail logs |
| `make prod/db` / `make prod/tunnel` | psql into prod, or forward prod Postgres to `localhost:5433` |
| `make prod/config` | Push `bot.service`, `Caddyfile` and `remote/.env` after changing them |
| `make prod/deploy` | Deploy from your laptop if CI is unavailable |

Run `make` to list every target.

### One-time setup

1. **Dev Discord app.** In the [Discord Developer Portal](https://discord.com/developers/applications), create a new application and copy its bot token into `.env` as `BOT_TOKEN`. Invite it to a test server with the `bot` and `applications.commands` scopes, then copy that server's ID into `DEV_GUILD_ID`.
2. **CI deploys.** Run `make ci/setup` and add the two secrets it prints under *GitHub → Settings → Secrets and variables → Actions*. Then, on the **Variables** tab, add `DEPLOY_ENABLED` = `true`. Until that variable exists, pushes to `main` only run tests and the deploy job is skipped.
