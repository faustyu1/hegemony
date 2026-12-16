GO ?= go
.PHONY: up db web image dev test verify down

.env:
	@umask 077; printf 'POSTGRES_PASSWORD=%s\nHEGEMONY_DB_PORT=55441\nADMIN_MODE=local\nADMIN_TELEGRAM_ID=1415937101\nTELEGRAM_BOT_ID=\n' "$$(openssl rand -hex 24)" > .env

db: .env
	podman compose up -d --wait db

web:
	cd web && bun install --frozen-lockfile && bun run build

image: web
	mkdir -p .build
	CGO_ENABLED=0 GOOS=linux GOARCH=$$(podman info --format '{{.Host.Arch}}') $(GO) build -trimpath -o .build/server ./cmd/server
	podman build --pull=never -t localhost/hegemony:dev -f Containerfile .

up: db image
	podman compose up -d --wait app

dev:
	cd web && bun run dev

test: db
	@set -a; . ./.env; export TEST_DATABASE_URL="postgres://hegemony:$$POSTGRES_PASSWORD@127.0.0.1:$$HEGEMONY_DB_PORT/hegemony?sslmode=disable"; $(GO) test -race -count=1 ./...

verify: test web
	$(GO) vet ./...
	cd web && bun run check

down:
	podman compose down

.PHONY: browser
browser: db web
	@set -a; . ./.env; export HEGEMONY_BROWSER=1 TEST_DATABASE_URL="postgres://hegemony:$$POSTGRES_PASSWORD@127.0.0.1:$$HEGEMONY_DB_PORT/hegemony?sslmode=disable"; $(GO) test -count=1 -run TestBrowserCampaign ./internal/server

.PHONY: contract
contract: db
	@set -ea; . ./.env; export TEST_DATABASE_URL="postgres://hegemony:$$POSTGRES_PASSWORD@127.0.0.1:$$HEGEMONY_DB_PORT/hegemony?sslmode=disable"; \
	export HEGEMONY_CONTRACT=$$(mktemp); trap 'rm -f "$$HEGEMONY_CONTRACT"' EXIT; \
	$(GO) test -count=1 -run '^TestContractSamples$$' ./internal/server; \
	uv run --no-project --python 3.13 --with openapi-spec-validator --with pyyaml python api/validate.py "$$HEGEMONY_CONTRACT"

.PHONY: cache-test
cache-test: db
	@set -ea; . ./.env; export TEST_DATABASE_URL="postgres://hegemony:$$POSTGRES_PASSWORD@127.0.0.1:$$HEGEMONY_DB_PORT/hegemony?sslmode=disable"; \
	instance=$$(podman run -d --rm -p 127.0.0.1::6379 docker.io/valkey/valkey:8-alpine); \
	trap 'podman rm -f "$$instance" >/dev/null' EXIT; \
	export HEGEMONY_TEST_VALKEY=$$(podman port "$$instance" 6379/tcp); \
	$(GO) test -count=1 -run '^TestValkey$$' ./internal/server
