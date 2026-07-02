// Package auth cuida de senhas (bcrypt) e tokens JWT (HS256).
package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// HashPassword gera um hash bcrypt com custo adequado.
func HashPassword(plain string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// CheckPassword compara senha em texto com o hash. Retorna nil se confere.
func CheckPassword(hash, plain string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain))
}

// Claims são as reivindicações do nosso JWT.
type Claims struct {
	UserID string `json:"uid"`
	jwt.RegisteredClaims
}

// Manager emite e valida tokens.
type Manager struct {
	secret []byte
	ttl    time.Duration
	issuer string
}

// NewManager cria um Manager. O segredo deve ter no mínimo 32 bytes.
func NewManager(secret string, ttl time.Duration) (*Manager, error) {
	if len(secret) < 32 {
		return nil, errors.New("segredo JWT muito curto (mínimo 32 bytes)")
	}
	return &Manager{secret: []byte(secret), ttl: ttl, issuer: "boleto-api"}, nil
}

// Generate cria um token assinado para o usuário.
func (m *Manager) Generate(userID string, now time.Time) (string, error) {
	claims := Claims{
		UserID: userID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.issuer,
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(m.ttl)),
			NotBefore: jwt.NewNumericDate(now),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(m.secret)
}

// Parse valida a assinatura/expiração e retorna as claims.
func (m *Manager) Parse(tokenStr string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
		// Fixa o algoritmo esperado — evita ataque de "alg=none" ou troca de algoritmo.
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("algoritmo inesperado: %v", t.Header["alg"])
		}
		return m.secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(m.issuer))
	if err != nil {
		return nil, err
	}
	return claims, nil
}
