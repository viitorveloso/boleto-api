package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/viitorveloso/boleto-api/internal/config"
	"github.com/viitorveloso/boleto-api/internal/domain"
	"github.com/viitorveloso/boleto-api/internal/febraban"
)

// BoletoStore é a porta de persistência de boletos e transações.
type BoletoStore interface {
	Create(ctx context.Context, b *domain.Boleto, emission *domain.Transaction, idempotencyKey string) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Boleto, error)
	GetByIdempotencyKey(ctx context.Context, key string) (*domain.Boleto, error)
	List(ctx context.Context, f domain.ListFilter) ([]domain.Boleto, error)
	MarkPaid(ctx context.Context, id uuid.UUID, payment *domain.Transaction) error
	Cancel(ctx context.Context, id uuid.UUID, cancellation *domain.Transaction) error
	ListTransactions(ctx context.Context, boletoID uuid.UUID) ([]domain.Transaction, error)
}

// BoletoService implementa os casos de uso de boletos.
type BoletoService struct {
	store BoletoStore
	bank  config.BankConfig
	now   func() time.Time
}

func NewBoletoService(store BoletoStore, bank config.BankConfig) *BoletoService {
	return &BoletoService{store: store, bank: bank, now: time.Now}
}

// EmitInput são os dados de entrada para emitir um boleto.
type EmitInput struct {
	DocumentNumber string
	AmountCents    int64
	DueDate        time.Time
	Payer          domain.Payer
	IdempotencyKey string
}

// Emit cria e registra um novo boleto (emissão). É idempotente quando uma
// IdempotencyKey é fornecida: chamadas repetidas com a mesma chave devolvem
// o mesmo boleto, sem duplicar.
func (s *BoletoService) Emit(ctx context.Context, in EmitInput) (*domain.Boleto, error) {
	if in.AmountCents <= 0 {
		return nil, fmt.Errorf("%w: valor deve ser positivo", domain.ErrInvalidInput)
	}
	// Curto-circuito de idempotência: já existe boleto para esta chave?
	if in.IdempotencyKey != "" {
		existing, err := s.store.GetByIdempotencyKey(ctx, in.IdempotencyKey)
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
	}

	now := s.now()
	id := uuid.New()
	ourNumber := s.generateOurNumber(now)

	campoLivre, err := febraban.CampoLivrePadrao(s.bank.Wallet, s.bank.Agency, s.bank.Account, ourNumber)
	if err != nil {
		return nil, fmt.Errorf("montar campo livre: %w", err)
	}

	fb, err := febraban.Gerar(febraban.Entrada{
		CodigoBanco: s.bank.Code,
		Moeda:       "9",
		Vencimento:  in.DueDate,
		ValorCents:  in.AmountCents,
		CampoLivre:  campoLivre,
	})
	if err != nil {
		return nil, fmt.Errorf("gerar boleto febraban: %w", err)
	}

	b := &domain.Boleto{
		ID:             id,
		BankCode:       s.bank.Code,
		Wallet:         s.bank.Wallet,
		OurNumber:      ourNumber,
		DocumentNumber: in.DocumentNumber,
		Payer:          in.Payer,
		AmountCents:    in.AmountCents,
		DueDate:        in.DueDate,
		Barcode:        fb.CodigoBarras,
		DigitableLine:  fb.LinhaDigitavel,
		Status:         domain.StatusRegistered,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	emission := &domain.Transaction{
		ID:          uuid.New(),
		BoletoID:    id,
		Type:        domain.TxEmission,
		AmountCents: in.AmountCents,
		OccurredAt:  now,
	}

	if err := s.store.Create(ctx, b, emission, in.IdempotencyKey); err != nil {
		// Corrida de idempotência: outra requisição criou primeiro.
		if errors.Is(err, domain.ErrConflict) && in.IdempotencyKey != "" {
			if existing, gErr := s.store.GetByIdempotencyKey(ctx, in.IdempotencyKey); gErr == nil {
				return existing, nil
			}
		}
		return nil, err
	}
	return b, nil
}

// Get retorna um boleto por ID.
func (s *BoletoService) Get(ctx context.Context, id uuid.UUID) (*domain.Boleto, error) {
	return s.store.GetByID(ctx, id)
}

// List retorna boletos paginados/filtrados.
func (s *BoletoService) List(ctx context.Context, f domain.ListFilter) ([]domain.Boleto, error) {
	return s.store.List(ctx, f)
}

// Transactions retorna o histórico de um boleto (valida existência).
func (s *BoletoService) Transactions(ctx context.Context, id uuid.UUID) ([]domain.Transaction, error) {
	if _, err := s.store.GetByID(ctx, id); err != nil {
		return nil, err
	}
	return s.store.ListTransactions(ctx, id)
}

// RegisterPayment marca o boleto como pago (simula callback de liquidação do banco).
// Se amountCents <= 0, assume o valor do boleto.
func (s *BoletoService) RegisterPayment(ctx context.Context, id uuid.UUID, amountCents int64, externalRef string) (*domain.Boleto, error) {
	b, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !b.CanTransition(domain.StatusPaid) {
		return nil, fmt.Errorf("%w: boleto em estado %s não pode ser pago", domain.ErrConflict, b.Status)
	}
	if amountCents <= 0 {
		amountCents = b.AmountCents
	}
	payment := &domain.Transaction{
		ID:          uuid.New(),
		BoletoID:    id,
		Type:        domain.TxPayment,
		AmountCents: amountCents,
		ExternalRef: externalRef,
		OccurredAt:  s.now(),
	}
	if err := s.store.MarkPaid(ctx, id, payment); err != nil {
		return nil, err
	}
	return s.store.GetByID(ctx, id)
}

// Cancel cancela um boleto ainda em aberto.
func (s *BoletoService) Cancel(ctx context.Context, id uuid.UUID, reason string) (*domain.Boleto, error) {
	b, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !b.CanTransition(domain.StatusCancelled) {
		return nil, fmt.Errorf("%w: boleto em estado %s não pode ser cancelado", domain.ErrConflict, b.Status)
	}
	cancellation := &domain.Transaction{
		ID:          uuid.New(),
		BoletoID:    id,
		Type:        domain.TxCancellation,
		AmountCents: 0,
		ExternalRef: reason,
		OccurredAt:  s.now(),
	}
	if err := s.store.Cancel(ctx, id, cancellation); err != nil {
		return nil, err
	}
	return s.store.GetByID(ctx, id)
}

// generateOurNumber produz um "nosso número" numérico de 11 dígitos.
// Demonstrativo: em produção, use uma sequência por convênio no banco.
func (s *BoletoService) generateOurNumber(now time.Time) string {
	return fmt.Sprintf("%011d", now.UnixMilli()%100000000000)
}
