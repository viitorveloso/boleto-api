-- Migração inicial. Idempotente (IF NOT EXISTS) — segura para rodar no boot.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- ------------------------------------------------------------------
-- Usuários da API (autenticação)
-- ------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS users (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    email         text        NOT NULL UNIQUE,
    password_hash text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- ------------------------------------------------------------------
-- Boletos
-- ------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS boletos (
    id               uuid        PRIMARY KEY,
    bank_code        text        NOT NULL,
    wallet           text        NOT NULL,
    our_number       text        NOT NULL,
    document_number  text        NOT NULL,
    payer_name       text        NOT NULL,
    payer_document   text        NOT NULL,
    payer_email      text        NOT NULL DEFAULT '',
    amount_cents     bigint      NOT NULL CHECK (amount_cents > 0),
    due_date         date        NOT NULL,
    barcode          text        NOT NULL,
    digitable_line   text        NOT NULL,
    status           text        NOT NULL DEFAULT 'REGISTERED',
    idempotency_key  text        UNIQUE,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_boletos_status     ON boletos (status);
CREATE INDEX IF NOT EXISTS idx_boletos_created_at ON boletos (created_at DESC);

-- ------------------------------------------------------------------
-- Transações (histórico imutável de eventos do boleto)
-- ------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS transactions (
    id           uuid        PRIMARY KEY,
    boleto_id    uuid        NOT NULL REFERENCES boletos (id) ON DELETE CASCADE,
    type         text        NOT NULL,           -- EMISSION | PAYMENT | CANCELLATION
    amount_cents bigint      NOT NULL,
    external_ref text        NOT NULL DEFAULT '',
    occurred_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_transactions_boleto ON transactions (boleto_id, occurred_at);
