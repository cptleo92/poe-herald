# Run `make` or `make help` to list targets.
#
# Mental model:
#   local = .env        -> "Poe Herald Dev" bot, local Postgres, commands only in DEV_GUILD_ID
#   prod  = remote/.env -> real bot on the droplet, prod Postgres, global commands
#   Deploys run on push to main (GitHub Actions) once the repo variable DEPLOY_ENABLED=true is set
#   (see `make ci/setup`). prod/* targets are for poking at prod.

DEPLOY_HOST ?= herald@138.197.67.190
VERSION     ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
LDFLAGS      = -s -X main.version=$(VERSION)
# Load local .env into a recipe's shell (for DB_DSN etc.).
LOCAL_ENV    = set -a && . ./.env && set +a

.DEFAULT_GOAL := help
.PHONY: help
help: ## List targets
	@grep -hE '^[a-zA-Z/_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*## "}{printf "  \033[36m%-20s\033[0m %s\n",$$1,$$2}'

## ---------- local ----------

.PHONY: dev
dev: ## Run the dev bot with hot reload (air)
	air

.PHONY: test
test: ## go vet + go test (same as CI)
	go vet ./...
	go test ./...

.PHONY: build
build: ## Build local + linux/amd64 binaries
	go build -ldflags='$(LDFLAGS)' -o=./bin/bot ./cmd
	GOOS=linux GOARCH=amd64 go build -ldflags='$(LDFLAGS)' -o=./bin/linux_amd64/bot ./cmd

.PHONY: cleanup
cleanup: ## tidy, fmt, vet
	go mod tidy
	go mod verify
	go fmt ./...
	go vet ./...

.PHONY: db/migrate
db/migrate: ## Apply migrations to the local DB
	$(LOCAL_ENV) && migrate -path ./migrations -database "$$DB_DSN" up

.PHONY: db/psql
db/psql: ## psql into the local DB
	$(LOCAL_ENV) && psql "$$DB_DSN"

.PHONY: dev/import-user
dev/import-user: ## Copy your linked GGG account from prod to local: make dev/import-user ID=<discord user id>
	@test -n "$(ID)" || (echo "usage: make dev/import-user ID=<discord user id>" && exit 1)
	DEPLOY_HOST=$(DEPLOY_HOST) scripts/import-user.sh $(ID)

## ---------- prod ----------

.PHONY: prod/status
prod/status: ## Health check + systemd status
	@curl -fsS https://bot.poe-herald.com/healthcheck && echo
	@ssh $(DEPLOY_HOST) 'systemctl status bot --no-pager -n 0'

.PHONY: prod/logs
prod/logs: ## Tail bot logs (Ctrl-C to stop)
	ssh -t $(DEPLOY_HOST) 'sudo journalctl -u bot -f -n 200'

.PHONY: prod/deploy
prod/deploy: build ## Manual deploy from laptop (CI does this on push to main when DEPLOY_ENABLED=true)
	DEPLOY_HOST=$(DEPLOY_HOST) VERSION=$(VERSION) scripts/deploy.sh

.PHONY: prod/config
prod/config: ## Push bot.service, Caddyfile and remote/.env to the droplet, then restart
	@test -f ./remote/.env || (echo "Create remote/.env with production vars" && exit 1)
	@for k in BOT_TOKEN DB_DSN CLIENT_ID CLIENT_SECRET REDIRECT_URI; do \
		grep -q "^$$k=" ./remote/.env || { echo "remote/.env is missing $$k"; exit 1; }; done
	@grep -q '^COHERE_API_KEY=' ./remote/.env || echo "warning: COHERE_API_KEY not in remote/.env, /chat will be disabled in prod"
	@! grep -q '^DEV_GUILD_ID=' ./remote/.env || (echo "remove DEV_GUILD_ID from remote/.env" && exit 1)
	rsync -P ./remote/bot.service ./remote/Caddyfile $(DEPLOY_HOST):~
	rsync -P ./remote/.env $(DEPLOY_HOST):~/poe-herald.env
	ssh -t $(DEPLOY_HOST) 'chmod 600 ~/poe-herald.env && sudo mv ~/bot.service /etc/systemd/system/ && sudo systemctl daemon-reload && sudo systemctl enable bot && sudo systemctl restart bot && sudo mv ~/Caddyfile /etc/caddy/ && sudo systemctl reload caddy'

.PHONY: prod/connect
prod/connect: ## SSH into the droplet
	ssh $(DEPLOY_HOST)

.PHONY: prod/db
prod/db: ## psql into the prod DB
	ssh -t $(DEPLOY_HOST) 'set -a && . ~/poe-herald.env && set +a && psql "$$DB_DSN"'

.PHONY: prod/tunnel
prod/tunnel: ## Forward prod Postgres to localhost:5433 (for local tools like cmd/rag against prod)
	@echo "prod DB on localhost:5433, Ctrl-C to close"
	ssh -N -L 5433:localhost:5432 $(DEPLOY_HOST)

.PHONY: prod/down
prod/down: ## Stop and disable the prod bot
	ssh -t $(DEPLOY_HOST) 'sudo systemctl stop bot && sudo systemctl disable bot'

## ---------- one-time ----------

.PHONY: ci/setup
ci/setup: ## Authorize a GitHub Actions deploy key on the droplet (run once)
	DEPLOY_HOST=$(DEPLOY_HOST) scripts/setup-ci.sh
