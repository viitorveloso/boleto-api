# Boleto API

API REST para **emissão, consulta e transações de boletos** de cobrança (padrão
FEBRABAN), escrita em Go com foco em **arquitetura limpa** e **segurança**.

![Go](https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-pgx-336791?logo=postgresql&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-distroless-2496ED?logo=docker&logoColor=white)
![License](https://img.shields.io/badge/license-MIT-green)

> Gera o **código de barras (44 posições)** e a **linha digitável (47 posições)**
> com os dígitos verificadores corretos (módulo 10 e módulo 11) e fator de
> vencimento — inclusive o *rollover* FEBRABAN de fev/2025.

---

## Stack

- **Go 1.23+** — linguagem principal
- **PostgreSQL** (pgx) — persistência com queries parametrizadas
- **JWT (HS256)** — autenticação
- **bcrypt** — hash de senhas
- **slog** — logs estruturados em JSON
- **Docker** (imagem distroless nonroot) — superfície mínima em produção

---

## Recursos

| Recurso | Descrição |
|---|---|
| Emissão de boleto | Gera código de barras + linha digitável válidos |
| Consulta | Busca por ID e listagem paginada por status |
| Transações | Histórico imutável: emissão, pagamento, cancelamento |
| Pagamento / Cancelamento | Máquina de estados com transições válidas |
| **Idempotência** | Header `Idempotency-Key` evita boletos duplicados em retries |
| **Autenticação** | JWT (HS256) com expiração curta |
| **Rate limiting** | Token bucket por IP |
| **Headers seguros** | HSTS, CSP, X-Frame-Options, nosniff… |
| **CORS** | Allowlist de origens (bloqueia `*` em produção) |
| Observabilidade | Logs estruturados (JSON/slog) + Request-ID |

---

## Arquitetura (hexagonal / ports & adapters)

```
cmd/api                 → ponto de entrada (bootstrap, graceful shutdown)
internal/
  ├── config            → carga e validação de ambiente (fail-fast)
  ├── domain            → entidades e regras (sem dependências externas)
  ├── febraban          → geração de código de barras / linha digitável (+ testes)
  ├── auth              → bcrypt + JWT
  ├── service           → casos de uso (orquestra domínio + portas)
  ├── repository/postgres → adaptador de persistência (pgx, queries parametrizadas)
  ├── httpapi           → handlers, middlewares, roteamento
  └── logger            → slog em JSON
```

O **domínio** não conhece HTTP nem banco. Os **serviços** dependem de *interfaces*
(portas), e o Postgres é apenas um *adapter* — trocável por outro banco ou por
mocks em testes.

---

## Decisões de segurança

- **SQL injection**: 100% das queries são parametrizadas (pgx), sem concatenação.
- **Segredos**: apenas via ambiente; `.env` está no `.gitignore`. O boot recusa
  segredo JWT com menos de 32 bytes e senha de admin padrão em produção.
- **Senhas**: hash **bcrypt**. Login não revela se o e-mail existe (anti-enumeração)
  e faz comparação de tempo constante mesmo quando o usuário não existe.
- **JWT**: algoritmo fixado em HS256 (bloqueia ataque `alg=none` / troca de
  algoritmo), com `exp` / `nbf` / `iss` validados.
- **Superfície mínima**: imagem final **distroless nonroot**, binário estático sem símbolos.
- **DoS básico**: rate limit por IP, timeouts de leitura/escrita, corpo limitado a 1 MiB.
- **Concorrência**: transições de status usam `UPDATE ... WHERE status='REGISTERED'`
  (compare-and-set) — evita pagamento duplicado em corrida.

---

## Como rodar

### Opção A — Docker (recomendado)

```bash
docker compose up --build -d      # sobe Postgres + API
docker compose logs -f api
```

### Opção B — Local

Pré-requisitos: **Go 1.23+** e um **Postgres** rodando.

```bash
cp .env.example .env              # ajuste as variáveis (gere um JWT_SECRET!)
go mod tidy                       # baixa dependências (gera go.sum)
go test ./...                     # roda os testes (inclui os do FEBRABAN)
go run ./cmd/api                  # sobe a API em :8080
```

> Gere um segredo forte: `openssl rand -base64 48`

---

## Endpoints

| Método | Rota | Auth | Descrição |
|---|---|---|---|
| `GET` | `/healthz` | — | Liveness |
| `GET` | `/readyz` | — | Readiness (checa o banco) |
| `POST` | `/api/v1/auth/login` | — | Login → JWT |
| `POST` | `/api/v1/boletos` | Sim | Emitir boleto |
| `GET` | `/api/v1/boletos` | Sim | Listar (`?status=&limit=&offset=`) |
| `GET` | `/api/v1/boletos/{id}` | Sim | Consultar |
| `POST` | `/api/v1/boletos/{id}/pay` | Sim | Registrar pagamento |
| `POST` | `/api/v1/boletos/{id}/cancel` | Sim | Cancelar |
| `GET` | `/api/v1/boletos/{id}/transactions` | Sim | Histórico |

### Exemplo de uso (curl)

```bash
# 1) Login
TOKEN=$(curl -s localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin@local","password":"admin123"}' | jq -r .access_token)

# 2) Emitir boleto (com idempotência)
curl -s localhost:8080/api/v1/boletos \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: pedido-42' \
  -d '{
        "document_number": "NF-001",
        "amount_cents": 15075,
        "due_date": "2026-08-15",
        "payer": { "name": "Fulano de Tal", "document": "12345678901" }
      }' | jq

# 3) Consultar
curl -s localhost:8080/api/v1/boletos/<id> -H "Authorization: Bearer $TOKEN" | jq

# 4) Registrar pagamento
curl -s -X POST localhost:8080/api/v1/boletos/<id>/pay \
  -H "Authorization: Bearer $TOKEN" | jq
```

---

## Notas importantes

- O **campo livre** do código de barras (25 posições) **varia por banco/carteira**.
  Aqui usamos um layout genérico e didático (`febraban.CampoLivrePadrao`). Para
  produção, implemente o layout oficial do banco/convênio.
- Não há integração real com nenhum banco/PSP — o pagamento é simulado via
  endpoint `/pay` (que representaria um webhook de liquidação).
- Ajuste o `module` no `go.mod` se o caminho do repositório for diferente de
  `github.com/viitorveloso/boleto-api`.

---

## Testes

```bash
go test ./... -race -count=1
```

Cobrem o núcleo FEBRABAN: tamanhos (44/47), consistência dos DVs mod10 e fator de
vencimento.

---

## Licença

Distribuído sob a licença MIT. Veja o arquivo [`LICENSE`](LICENSE) para detalhes.
