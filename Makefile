.PHONY: help tidy run build test lint up down logs psql

help: ## Mostra esta ajuda
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

tidy: ## Baixa/organiza dependências (gera go.sum)
	go mod tidy

run: ## Roda a API localmente (precisa do Postgres no ar)
	go run ./cmd/api

build: ## Compila o binário em ./bin
	go build -trimpath -ldflags="-s -w" -o bin/boleto-api ./cmd/api

test: ## Roda os testes
	go test ./... -race -count=1

up: ## Sobe Postgres + API via Docker
	docker compose up --build -d

down: ## Derruba os containers
	docker compose down

logs: ## Mostra os logs da API
	docker compose logs -f api

psql: ## Abre um psql no banco
	docker compose exec db psql -U boleto -d boleto
