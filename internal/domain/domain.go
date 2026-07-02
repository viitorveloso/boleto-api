// Package domain contém as entidades centrais e regras do negócio,
// sem dependência de framework, banco ou transporte HTTP.
package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Erros de domínio. As camadas superiores mapeiam para status HTTP.
var (
	ErrNotFound     = errors.New("recurso não encontrado")
	ErrConflict     = errors.New("conflito de estado")
	ErrInvalidInput = errors.New("entrada inválida")
	ErrUnauthorized = errors.New("não autorizado")
)

// BoletoStatus representa o ciclo de vida do boleto.
type BoletoStatus string

const (
	StatusRegistered BoletoStatus = "REGISTERED"
	StatusPaid       BoletoStatus = "PAID"
	StatusCancelled  BoletoStatus = "CANCELLED"
	StatusExpired    BoletoStatus = "EXPIRED"
)

// TransactionType categoriza um evento no histórico do boleto.
type TransactionType string

const (
	TxEmission     TransactionType = "EMISSION"
	TxPayment      TransactionType = "PAYMENT"
	TxCancellation TransactionType = "CANCELLATION"
)

// Payer é o pagador (sacado) do boleto.
type Payer struct {
	Name     string `json:"name"`
	Document string `json:"document"` // CPF ou CNPJ (somente dígitos)
	Email    string `json:"email,omitempty"`
}

// Boleto é a entidade principal.
type Boleto struct {
	ID             uuid.UUID    `json:"id"`
	BankCode       string       `json:"bank_code"`
	Wallet         string       `json:"wallet"`
	OurNumber      string       `json:"our_number"`      // nosso número
	DocumentNumber string       `json:"document_number"` // número do documento (seu)
	Payer          Payer        `json:"payer"`
	AmountCents    int64        `json:"amount_cents"`
	DueDate        time.Time    `json:"due_date"`
	Barcode        string       `json:"barcode"`        // 44 dígitos
	DigitableLine  string       `json:"digitable_line"` // 47 dígitos (linha digitável)
	Status         BoletoStatus `json:"status"`
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
}

// CanTransition indica se o boleto pode sair do estado atual para `to`.
func (b Boleto) CanTransition(to BoletoStatus) bool {
	if b.Status != StatusRegistered {
		return false // estados PAID/CANCELLED/EXPIRED são terminais
	}
	switch to {
	case StatusPaid, StatusCancelled, StatusExpired:
		return true
	default:
		return false
	}
}

// Transaction é um evento imutável no histórico do boleto.
type Transaction struct {
	ID          uuid.UUID       `json:"id"`
	BoletoID    uuid.UUID       `json:"boleto_id"`
	Type        TransactionType `json:"type"`
	AmountCents int64           `json:"amount_cents"`
	ExternalRef string          `json:"external_ref,omitempty"`
	OccurredAt  time.Time       `json:"occurred_at"`
}

// ListFilter parametriza a listagem paginada de boletos.
type ListFilter struct {
	Status string
	Limit  int
	Offset int
}

// User é um usuário autenticável da API.
type User struct {
	ID           uuid.UUID `json:"id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}
