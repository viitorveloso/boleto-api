// Package httpapi expõe a API HTTP: roteamento, middlewares e handlers.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-playground/validator/v10"

	"github.com/viitorveloso/boleto-api/internal/domain"
)

// validate é reutilizado (é seguro para concorrência).
var validate = validator.New(validator.WithRequiredStructEnabled())

// errorBody é o formato padrão de erro da API.
type errorBody struct {
	Error     string `json:"error"`
	RequestID string `json:"request_id,omitempty"`
}

// writeJSON serializa v como JSON com o status informado.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// writeError mapeia erros de domínio para status HTTP e responde em JSON.
// Nunca vaza detalhes internos ao cliente.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	msg := "erro interno"

	switch {
	case errors.Is(err, domain.ErrNotFound):
		status, msg = http.StatusNotFound, "recurso não encontrado"
	case errors.Is(err, domain.ErrConflict):
		status, msg = http.StatusConflict, "conflito de estado do recurso"
	case errors.Is(err, domain.ErrInvalidInput):
		status, msg = http.StatusBadRequest, err.Error()
	case errors.Is(err, domain.ErrUnauthorized):
		status, msg = http.StatusUnauthorized, "credenciais inválidas"
	}

	writeJSON(w, status, errorBody{Error: msg, RequestID: middleware.GetReqID(r.Context())})
}

// badRequest responde 400 com uma mensagem explícita (validação de entrada).
func badRequest(w http.ResponseWriter, r *http.Request, msg string) {
	writeJSON(w, http.StatusBadRequest, errorBody{Error: msg, RequestID: middleware.GetReqID(r.Context())})
}

// decodeAndValidate faz o parse do corpo JSON (com limite de tamanho) e valida
// as struct tags. Retorna false e já responde 400 em caso de erro.
func decodeAndValidate(w http.ResponseWriter, r *http.Request, dst any) bool {
	// Limita o corpo a 1 MiB para evitar abuso de memória.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		badRequest(w, r, "JSON inválido: "+err.Error())
		return false
	}
	if err := validate.Struct(dst); err != nil {
		badRequest(w, r, "validação falhou: "+err.Error())
		return false
	}
	return true
}
