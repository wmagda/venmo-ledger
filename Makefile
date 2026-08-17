.PHONY: fmt test run docker-up docker-down migrate

fmt:
	gofmt -s -w internal/ cmd/

test:
	go test ./...

run: ## Gmail poll + Venmo parser worker
	go run ./cmd/worker

docker-up:
	docker compose up -d

docker-down:
	docker compose down

migrate:
	@echo "Copy supabase/migrations/v1__init.sql into Supabase SQL Editor"
	@echo "  or run: supabase db push"

generate-token: ## Gmail OAuth setup
	go run ./cmd/generate_token

deploy: ## Build and restart systemd service
	go build -o venmo-worker ./cmd/worker && systemctl --user restart venmo-worker.service
