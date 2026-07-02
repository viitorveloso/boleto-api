// Package service contém a lógica de aplicação (casos de uso), orquestrando
// domínio, repositórios e componentes de segurança.
package service

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/viitorveloso/boleto-api/internal/auth"
	"github.com/viitorveloso/boleto-api/internal/domain"
)

// UserStore é a porta de persistência de usuários.
type UserStore interface {
	Create(ctx context.Context, u *domain.User) error
	GetByEmail(ctx context.Context, email string) (*domain.User, error)
}

// AuthService cuida de login e criação de usuários.
type AuthService struct {
	users UserStore
	jwt   *auth.Manager
	now   func() time.Time
}

func NewAuthService(users UserStore, jwt *auth.Manager) *AuthService {
	return &AuthService{users: users, jwt: jwt, now: time.Now}
}

// Login valida credenciais e devolve um JWT. Retorna domain.ErrUnauthorized
// de forma genérica (não revela se o e-mail existe) para não facilitar
// enumeração de usuários.
func (s *AuthService) Login(ctx context.Context, email, password string) (string, error) {
	u, err := s.users.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			// Ainda assim gastamos tempo comparando um hash fictício para
			// mitigar timing attacks de enumeração.
			_ = auth.CheckPassword("$2a$10$invalidinvalidinvalidinvalidinvalidinvalidinvalidinva", password)
			return "", domain.ErrUnauthorized
		}
		return "", err
	}
	if err := auth.CheckPassword(u.PasswordHash, password); err != nil {
		return "", domain.ErrUnauthorized
	}
	return s.jwt.Generate(u.ID.String(), s.now())
}

// EnsureUser cria o usuário se ele ainda não existir (usado para semear o admin).
func (s *AuthService) EnsureUser(ctx context.Context, email, password string) error {
	if _, err := s.users.GetByEmail(ctx, email); err == nil {
		return nil // já existe
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	u := &domain.User{
		ID:           uuid.New(),
		Email:        email,
		PasswordHash: hash,
		CreatedAt:    s.now(),
	}
	if err := s.users.Create(ctx, u); err != nil && !errors.Is(err, domain.ErrConflict) {
		return err
	}
	return nil
}
