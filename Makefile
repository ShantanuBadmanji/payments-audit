.PHONY: api test test-integration vet indexes upgrade sync-roles seed superadmin purge-test-dbs web web-test web-check web-build check build docker e2e

# Run npm with the project's Node version (.nvmrc) when nvm is installed.
NPM := bash -c 'export NVM_DIR="$$HOME/.nvm"; [ -s "$$NVM_DIR/nvm.sh" ] && . "$$NVM_DIR/nvm.sh" >/dev/null && nvm use >/dev/null; cd web && npm "$$@"' npm

## ---- API (Go) ----

api: ## run the API on :8080 (reads server/.env)
	cd server && go run ./cmd/api

test: ## unit tests only (integration tests skip)
	cd server && go test ./...

test-integration: ## unit + integration tests against MONGODB_TEST_URI from server/.env
	cd server && PAMS_INTEGRATION=1 go test -count=1 ./...

vet:
	cd server && go vet ./... && gofmt -l . | (! grep .)

indexes: ## create collections and indexes
	cd server && go run ./cmd/pamsctl ensure-indexes

upgrade: ## bring existing data up to date after pulling changes: roles, derived fields (safe to rerun)
	cd server && go run ./cmd/pamsctl upgrade

sync-roles: ## give existing orgs new system roles and permissions (safe to rerun)
	cd server && go run ./cmd/pamsctl sync-roles

seed: ## create the demo org and users (prompts for a password)
	cd server && go run ./cmd/pamsctl seed-demo

superadmin: ## make superadmin EMAIL=you@example.com
	cd server && go run ./cmd/pamsctl create-superadmin -email "$(EMAIL)"

purge-test-dbs: ## empty pams_test_* / pams_e2e_* databases left by interrupted test runs
	cd server && go run ./cmd/pamsctl purge-test-dbs

## ---- Web (React) ----

web: ## run the web app on :5173 (proxies /api to :8080)
	$(NPM) run dev

web-test:
	$(NPM) test

web-check: ## typecheck + lint
	$(NPM) run typecheck && $(NPM) run lint

web-build:
	$(NPM) run build

check: vet test web-check web-test ## everything that runs without a database

## ---- Production build ----

build: ## one binary serving the API and the web app: server/bin/pams-api
	$(NPM) run build
	rm -rf server/internal/webui/dist && cp -r web/dist server/internal/webui/dist
	cd server && CGO_ENABLED=0 go build -trimpath -tags embedui -o bin/pams-api ./cmd/api

docker: ## build the deployable image (needs Docker)
	docker build -t pams .

e2e: build ## browser test of the production build against a throwaway pams_e2e_* database
	$(NPM) run e2e; status=$$?; cd server && go run ./cmd/pamsctl purge-test-dbs >/dev/null; exit $$status
