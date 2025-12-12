SHELL := /bin/bash

.DEFAULT_GOAL := help

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | sed -E 's/:.*?## /\t- /'

up: ## Start all containers in background
	docker compose up -d --build
	docker compose ps
	docker compose logs -f --tail=50

down: ## Stop and remove containers/volumes
	docker compose down -v

ps: ## Show container status
	docker compose ps

logs: ## Tail logs
	docker compose logs -f --tail=100

api-sh: ## Shell into api container
	docker compose exec api sh

web-sh: ## Shell into frontend container
	docker compose exec frontend sh

db-sh: ## Shell into Postgres
	docker compose exec db psql -U $$POSTGRES_USER -d $$POSTGRES_DB
