package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/viitorveloso/boleto-api/internal/auth"
	"github.com/viitorveloso/boleto-api/internal/config"
)

// Deps agrega as dependências do roteador.
type Deps struct {
	Config  config.Config
	Logger  *slog.Logger
	JWT     *auth.Manager
	Auth    *AuthHandler
	Boleto  *BoletoHandler
	Health  *HealthHandler
}

// NewRouter monta a cadeia de middlewares e as rotas.
func NewRouter(d Deps) http.Handler {
	r := chi.NewRouter()

	// Ordem importa: identidade -> log -> recover -> segurança -> limites.
	r.Use(middleware.RealIP)
	r.Use(middleware.RequestID)
	r.Use(RequestLogger(d.Logger))
	r.Use(middleware.Recoverer)
	r.Use(SecureHeaders)
	r.Use(CORS(d.Config.CORSOrigins))
	r.Use(middleware.Timeout(30 * time.Second))
	r.Use(RateLimit(d.Config.RateLimitRPS, d.Config.RateLimitBurst))

	// Health checks (públicos).
	r.Get("/healthz", d.Health.Live)
	r.Get("/readyz", d.Health.Ready)

	r.Route("/api/v1", func(r chi.Router) {
		// Público.
		r.Post("/auth/login", d.Auth.Login)

		// Protegido por JWT.
		r.Group(func(r chi.Router) {
			r.Use(Authenticator(d.JWT))

			r.Post("/boletos", d.Boleto.Emit)
			r.Get("/boletos", d.Boleto.List)
			r.Get("/boletos/{id}", d.Boleto.Get)
			r.Post("/boletos/{id}/pay", d.Boleto.Pay)
			r.Post("/boletos/{id}/cancel", d.Boleto.Cancel)
			r.Get("/boletos/{id}/transactions", d.Boleto.Transactions)
		})
	})

	return r
}
