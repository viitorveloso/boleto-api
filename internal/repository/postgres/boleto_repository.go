package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/viitorveloso/boleto-api/internal/domain"
)

// BoletoRepository persiste boletos e suas transações.
type BoletoRepository struct {
	pool *pgxpool.Pool
}

func NewBoletoRepository(pool *pgxpool.Pool) *BoletoRepository {
	return &BoletoRepository{pool: pool}
}

const boletoColumns = `
	id::text, bank_code, wallet, our_number, document_number,
	payer_name, payer_document, payer_email,
	amount_cents, due_date, barcode, digitable_line, status,
	created_at, updated_at`

// Create grava o boleto e sua transação de emissão atomicamente.
// `idempotencyKey` pode ser vazio. Retorna domain.ErrConflict se a chave
// de idempotência já foi usada.
func (r *BoletoRepository) Create(ctx context.Context, b *domain.Boleto, emission *domain.Transaction, idempotencyKey string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // no-op se já houve commit

	var key any
	if idempotencyKey != "" {
		key = idempotencyKey
	}

	const insBoleto = `
		INSERT INTO boletos (
			id, bank_code, wallet, our_number, document_number,
			payer_name, payer_document, payer_email,
			amount_cents, due_date, barcode, digitable_line, status, idempotency_key)
		VALUES ($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`
	_, err = tx.Exec(ctx, insBoleto,
		b.ID.String(), b.BankCode, b.Wallet, b.OurNumber, b.DocumentNumber,
		b.Payer.Name, b.Payer.Document, b.Payer.Email,
		b.AmountCents, b.DueDate, b.Barcode, b.DigitableLine, string(b.Status), key)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.ErrConflict
		}
		return err
	}

	if err := insertTransaction(ctx, tx, emission); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// GetByID retorna um boleto por ID. domain.ErrNotFound se ausente.
func (r *BoletoRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Boleto, error) {
	q := `SELECT ` + boletoColumns + ` FROM boletos WHERE id = $1::uuid`
	return scanBoleto(r.pool.QueryRow(ctx, q, id.String()))
}

// GetByIdempotencyKey retorna o boleto associado à chave, se houver.
func (r *BoletoRepository) GetByIdempotencyKey(ctx context.Context, key string) (*domain.Boleto, error) {
	q := `SELECT ` + boletoColumns + ` FROM boletos WHERE idempotency_key = $1`
	return scanBoleto(r.pool.QueryRow(ctx, q, key))
}

// List retorna boletos paginados, opcionalmente filtrados por status.
func (r *BoletoRepository) List(ctx context.Context, f domain.ListFilter) ([]domain.Boleto, error) {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 20
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	q := `SELECT ` + boletoColumns + ` FROM boletos`
	args := []any{}
	if f.Status != "" {
		q += ` WHERE status = $1`
		args = append(args, f.Status)
	}
	q += ` ORDER BY created_at DESC LIMIT $` + itoa(len(args)+1) + ` OFFSET $` + itoa(len(args)+2)
	args = append(args, f.Limit, f.Offset)

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Boleto, 0, f.Limit)
	for rows.Next() {
		b, err := scanBoletoRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// MarkPaid atualiza o status para PAID e grava a transação de pagamento,
// atomicamente. Usa comparação de status na cláusula WHERE para evitar corrida
// (dois pagamentos simultâneos). Retorna domain.ErrConflict se já não estava
// REGISTERED.
func (r *BoletoRepository) MarkPaid(ctx context.Context, id uuid.UUID, payment *domain.Transaction) error {
	return r.transition(ctx, id, domain.StatusPaid, payment)
}

// Cancel muda o status para CANCELLED e grava a transação de cancelamento.
func (r *BoletoRepository) Cancel(ctx context.Context, id uuid.UUID, cancellation *domain.Transaction) error {
	return r.transition(ctx, id, domain.StatusCancelled, cancellation)
}

func (r *BoletoRepository) transition(ctx context.Context, id uuid.UUID, to domain.BoletoStatus, txn *domain.Transaction) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	const upd = `
		UPDATE boletos SET status = $1, updated_at = now()
		WHERE id = $2::uuid AND status = 'REGISTERED'`
	ct, err := tx.Exec(ctx, upd, string(to), id.String())
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		// Ou não existe, ou não estava REGISTERED. Distingue os dois casos.
		if _, err := r.GetByID(ctx, id); errors.Is(err, domain.ErrNotFound) {
			return domain.ErrNotFound
		}
		return domain.ErrConflict
	}

	if err := insertTransaction(ctx, tx, txn); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ListTransactions retorna o histórico de um boleto.
func (r *BoletoRepository) ListTransactions(ctx context.Context, boletoID uuid.UUID) ([]domain.Transaction, error) {
	const q = `
		SELECT id::text, boleto_id::text, type, amount_cents, external_ref, occurred_at
		FROM transactions WHERE boleto_id = $1::uuid ORDER BY occurred_at`
	rows, err := r.pool.Query(ctx, q, boletoID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.Transaction{}
	for rows.Next() {
		var (
			t              domain.Transaction
			idStr, bIDStr  string
			typ            string
		)
		if err := rows.Scan(&idStr, &bIDStr, &typ, &t.AmountCents, &t.ExternalRef, &t.OccurredAt); err != nil {
			return nil, err
		}
		t.ID = uuid.MustParse(idStr)
		t.BoletoID = uuid.MustParse(bIDStr)
		t.Type = domain.TransactionType(typ)
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---- helpers de scan ----

// row abstrai QueryRow e uma linha de Query (ambos têm Scan).
type row interface {
	Scan(dest ...any) error
}

func insertTransaction(ctx context.Context, tx pgx.Tx, t *domain.Transaction) error {
	const q = `
		INSERT INTO transactions (id, boleto_id, type, amount_cents, external_ref, occurred_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6)`
	_, err := tx.Exec(ctx, q,
		t.ID.String(), t.BoletoID.String(), string(t.Type), t.AmountCents, t.ExternalRef, t.OccurredAt)
	return err
}

func scanBoleto(r row) (*domain.Boleto, error) {
	b, err := scanBoletoRow(r)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return b, nil
}

func scanBoletoRow(r row) (*domain.Boleto, error) {
	var (
		b      domain.Boleto
		idStr  string
		status string
	)
	err := r.Scan(
		&idStr, &b.BankCode, &b.Wallet, &b.OurNumber, &b.DocumentNumber,
		&b.Payer.Name, &b.Payer.Document, &b.Payer.Email,
		&b.AmountCents, &b.DueDate, &b.Barcode, &b.DigitableLine, &status,
		&b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	b.ID = uuid.MustParse(idStr)
	b.Status = domain.BoletoStatus(status)
	return &b, nil
}

// itoa local para montar placeholders sem importar strconv em todo lugar.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [4]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
