.PHONY: up down migrate sqlc sensors test-be test-fe check e2e

up:
	docker compose up -d postgres valkey

down:
	docker compose down

migrate:
	goose -dir backend/migrations postgres "$(DATABASE_URL)" up

sqlc:
	cd backend && sqlc generate && sqlc verify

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
