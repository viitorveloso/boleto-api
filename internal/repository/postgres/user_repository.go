package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/viitorveloso/boleto-api/internal/domain"
)

// UserRepository persiste usuários.
type UserRepository struct {
	pool *pgxpool.Pool
}

func NewUserRepository(pool *pgxpool.Pool) *UserRepository {
	return &UserRepository{pool: pool}
}

// Create insere um novo usuário. Retorna domain.ErrConflict se o e-mail já existe.
func (r *UserRepository) Create(ctx context.Context, u *domain.User) error {
	const q = `
		INSERT INTO users (id, email, password_hash)
		VALUES ($1::uuid, $2, $3)`
	_, err := r.pool.Exec(ctx, q, u.ID.String(), u.Email, u.PasswordHash)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.ErrConflict
		}
		return err
	}
	return nil
}

// GetByEmail busca um usuário pelo e-mail. Retorna domain.ErrNotFound se ausente.
func (r *UserRepository) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	const q = `
		SELECT id::text, email, password_hash, created_at
		FROM users WHERE email = $1`
	var (
		u     domain.User
		idStr string
	)
	err := r.pool.QueryRow(ctx, q, email).Scan(&idStr, &u.Email, &u.PasswordHash, &u.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	u.ID = uuid.MustParse(idStr)
	return &u, nil
}
