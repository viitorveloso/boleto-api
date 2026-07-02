// Comando api: ponto de entrada do serviço de boletos.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/viitorveloso/boleto-api/internal/auth"
	"github.com/viitorveloso/boleto-api/internal/config"
	"github.com/viitorveloso/boleto-api/internal/httpapi"
	"github.com/viitorveloso/boleto-api/internal/logger"
	"github.com/viitorveloso/boleto-api/internal/repository/postgres"
	"github.com/viitorveloso/boleto-api/internal/service"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	log := logger.New(cfg.LogLevel)
	log.Info("iniciando boleto-api", "env", cfg.Env, "port", cfg.Port)

	// Contexto encerrado por SIGINT/SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Banco de dados.
	pool, err := postgres.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("banco: %w", err)
	}
	defer pool.Close()

	if err := postgres.RunMigrations(ctx, pool); err != nil {
		return fmt.Errorf("migrações: %w", err)
	}
	log.Info("migrações aplicadas")

	// Componentes de segurança.
	jwtMgr, err := auth.NewManager(cfg.JWTSecret, cfg.JWTTTL)
	if err != nil {
		return fmt.Errorf("jwt: %w", err)
	}

	// Repositórios e serviços.
	userRepo := postgres.NewUserRepository(pool)
	boletoRepo := postgres.NewBoletoRepository(pool)

	authSvc := service.NewAuthService(userRepo, jwtMgr)
	boletoSvc := service.NewBoletoService(boletoRepo, cfg.Bank)

	// Semeia o usuário admin (idempotente).
	if err := authSvc.EnsureUser(ctx, cfg.AdminEmail, cfg.AdminPassword); err != nil {
		return fmt.Errorf("seed admin: %w", err)
	}
	log.Info("usuário admin garantido", "email", cfg.AdminEmail)

	// Roteador HTTP.
	handler := httpapi.NewRouter(httpapi.Deps{
		Config: cfg,
		Logger: log,
		JWT:    jwtMgr,
		Auth:   httpapi.NewAuthHandler(authSvc),
		Boleto: httpapi.NewBoletoHandler(boletoSvc),
		Health: httpapi.NewHealthHandler(pool),
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadTimeout:       cfg.ReadTimeout,
		ReadHeaderTimeout: cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    1 << 20,
	}

	// Sobe o servidor em background.
	serverErr := make(chan error, 1)
	go func() {
		log.Info("servidor HTTP ouvindo", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	// Aguarda sinal de parada ou erro do servidor.
	select {
	case err := <-serverErr:
		return fmt.Errorf("servidor: %w", err)
	case <-ctx.Done():
		log.Info("sinal recebido, encerrando graciosamente...")
	}

	// Shutdown gracioso com prazo.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	log.Info("encerrado com sucesso")
	return nil
}
