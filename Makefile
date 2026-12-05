.PHONY: up down migrate migrate-down seed sqlc sensors test-be test-fe check e2e

DATABASE_URL ?= postgres://topmd:topmd@localhost:5433/topmd_crm?sslmode=disable

up:
	docker compose up -d postgres valkey

down:
	docker compose down

migrate:
	goose -dir backend/migrations postgres "$(DATABASE_URL)" up

migrate-down:
	goose -dir backend/migrations postgres "$(DATABASE_URL)" down

seed:
	cd backend && DATABASE_URL="$(DATABASE_URL)" go run ./cmd/seed

sqlc:
	cd backend && sqlc generate && sqlc diff

sensors:
	./scripts/check-tenancy.sh
	./scripts/check-no-raw-sql.sh

test-be:
	cd backend && go test -race ./...

test-fe:
	cd frontend && npm run check && npm test

check: sqlc sensors test-be test-fe

e2e:
	cd frontend && npx playwright test
