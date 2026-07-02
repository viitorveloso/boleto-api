// Package config carrega e valida a configuração da aplicação a partir do
// ambiente. Falha rápido (fail-fast) no boot se algo essencial estiver ausente.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Env  string
	Port string

	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
	LogLevel     string

	DatabaseURL string

	JWTSecret string
	JWTTTL    time.Duration

	AdminEmail    string
	AdminPassword string

	CORSOrigins []string

	RateLimitRPS   float64
	RateLimitBurst int

	Bank BankConfig
}

// BankConfig são os dados do beneficiário usados para compor o campo livre
// do código de barras. Em produção, isto normalmente vem de um cadastro por
// convênio/carteira — aqui simplificamos via ambiente.
type BankConfig struct {
	Code    string
	Agency  string
	Account string
	Wallet  string
}

func (c Config) IsProduction() bool { return c.Env == "production" }

// Load lê o .env (se existir) e depois as variáveis de ambiente.
func Load() (Config, error) {
	// Ignoramos o erro: em produção normalmente não há arquivo .env.
	_ = godotenv.Load()

	cfg := Config{
		Env:            getEnv("APP_ENV", "development"),
		Port:           getEnv("HTTP_PORT", "8080"),
		ReadTimeout:    getDuration("HTTP_READ_TIMEOUT", 10*time.Second),
		WriteTimeout:   getDuration("HTTP_WRITE_TIMEOUT", 15*time.Second),
		IdleTimeout:    getDuration("HTTP_IDLE_TIMEOUT", 60*time.Second),
		LogLevel:       getEnv("LOG_LEVEL", "info"),
		DatabaseURL:    os.Getenv("DATABASE_URL"),
		JWTSecret:      os.Getenv("JWT_SECRET"),
		JWTTTL:         getDuration("JWT_TTL", 15*time.Minute),
		AdminEmail:     getEnv("API_ADMIN_EMAIL", "admin@local"),
		AdminPassword:  os.Getenv("API_ADMIN_PASSWORD"),
		CORSOrigins:    splitAndTrim(getEnv("CORS_ORIGINS", "http://localhost:3000")),
		RateLimitRPS:   getFloat("RATE_LIMIT_RPS", 10),
		RateLimitBurst: getInt("RATE_LIMIT_BURST", 20),
		Bank: BankConfig{
			Code:    getEnv("BANK_CODE", "001"),
			Agency:  getEnv("BANK_AGENCY", "1234"),
			Account: getEnv("BANK_ACCOUNT", "00012345"),
			Wallet:  getEnv("BANK_WALLET", "17"),
		},
	}

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) validate() error {
	if c.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL é obrigatório")
	}
	if len(c.JWTSecret) < 32 {
		return fmt.Errorf("JWT_SECRET deve ter no mínimo 32 bytes (tem %d)", len(c.JWTSecret))
	}
	if c.AdminPassword == "" {
		return fmt.Errorf("API_ADMIN_PASSWORD é obrigatório")
	}
	if c.IsProduction() {
		if c.AdminPassword == "admin123" || c.AdminPassword == "troque-esta-senha" {
			return fmt.Errorf("recuse-se a subir em produção com senha de admin padrão")
		}
		for _, o := range c.CORSOrigins {
			if o == "*" {
				return fmt.Errorf("CORS '*' é proibido em produção")
			}
		}
	}
	return nil
}

// ---- helpers ----

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getDuration(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

func getInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func getFloat(key string, def float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

func splitAndTrim(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
