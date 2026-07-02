package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/viitorveloso/boleto-api/internal/domain"
	"github.com/viitorveloso/boleto-api/internal/febraban"
	"github.com/viitorveloso/boleto-api/internal/service"
)

// BoletoHandler expõe os endpoints de boletos.
type BoletoHandler struct {
	svc *service.BoletoService
}

func NewBoletoHandler(svc *service.BoletoService) *BoletoHandler {
	return &BoletoHandler{svc: svc}
}

// ---- DTOs ----

type payerRequest struct {
	Name     string `json:"name" validate:"required,max=120"`
	Document string `json:"document" validate:"required,min=11,max=14,numeric"`
	Email    string `json:"email" validate:"omitempty,email"`
}

type emitRequest struct {
	DocumentNumber string       `json:"document_number" validate:"required,max=30"`
	AmountCents    int64        `json:"amount_cents" validate:"required,gt=0"`
	DueDate        string       `json:"due_date" validate:"required,datetime=2006-01-02"`
	Payer          payerRequest `json:"payer" validate:"required"`
}

type payRequest struct {
	AmountCents int64  `json:"amount_cents" validate:"omitempty,gte=0"`
	ExternalRef string `json:"external_ref" validate:"omitempty,max=100"`
}

type cancelRequest struct {
	Reason string `json:"reason" validate:"omitempty,max=200"`
}

// boletoResponse adiciona a linha digitável formatada à representação do boleto.
type boletoResponse struct {
	*domain.Boleto
	DigitableLineFormatted string `json:"digitable_line_formatted"`
}

func toBoletoResponse(b *domain.Boleto) boletoResponse {
	return boletoResponse{Boleto: b, DigitableLineFormatted: febraban.FormatarLinha(b.DigitableLine)}
}

// Emit cria um boleto.
//
//	POST /api/v1/boletos      (cabeçalho opcional: Idempotency-Key)
func (h *BoletoHandler) Emit(w http.ResponseWriter, r *http.Request) {
	var req emitRequest
	if !decodeAndValidate(w, r, &req) {
		return
	}
	due, err := time.Parse("2006-01-02", req.DueDate)
	if err != nil {
		badRequest(w, r, "due_date inválida (use YYYY-MM-DD)")
		return
	}

	b, err := h.svc.Emit(r.Context(), service.EmitInput{
		DocumentNumber: req.DocumentNumber,
		AmountCents:    req.AmountCents,
		DueDate:        due,
		Payer: domain.Payer{
			Name:     req.Payer.Name,
			Document: req.Payer.Document,
			Email:    req.Payer.Email,
		},
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toBoletoResponse(b))
}

// Get retorna um boleto por ID (consulta).
//
//	GET /api/v1/boletos/{id}
func (h *BoletoHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	b, err := h.svc.Get(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toBoletoResponse(b))
}

// List lista boletos.
//
//	GET /api/v1/boletos?status=REGISTERED&limit=20&offset=0
func (h *BoletoHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := domain.ListFilter{
		Status: q.Get("status"),
		Limit:  atoiDefault(q.Get("limit"), 20),
		Offset: atoiDefault(q.Get("offset"), 0),
	}
	items, err := h.svc.List(r.Context(), filter)
	if err != nil {
		writeError(w, r, err)
		return
	}
	resp := make([]boletoResponse, 0, len(items))
	for i := range items {
		resp = append(resp, toBoletoResponse(&items[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": resp, "count": len(resp)})
}

// Pay registra o pagamento (simula liquidação bancária).
//
//	POST /api/v1/boletos/{id}/pay
func (h *BoletoHandler) Pay(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req payRequest
	// Corpo é opcional aqui: aceita vazio.
	if r.ContentLength > 0 {
		if !decodeAndValidate(w, r, &req) {
			return
		}
	}
	b, err := h.svc.RegisterPayment(r.Context(), id, req.AmountCents, req.ExternalRef)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toBoletoResponse(b))
}

// Cancel cancela um boleto.
//
//	POST /api/v1/boletos/{id}/cancel
func (h *BoletoHandler) Cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req cancelRequest
	if r.ContentLength > 0 {
		if !decodeAndValidate(w, r, &req) {
			return
		}
	}
	b, err := h.svc.Cancel(r.Context(), id, req.Reason)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toBoletoResponse(b))
}

// Transactions retorna o histórico do boleto.
//
//	GET /api/v1/boletos/{id}/transactions
func (h *BoletoHandler) Transactions(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	txns, err := h.svc.Transactions(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": txns, "count": len(txns)})
}

// ---- helpers ----

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	raw := chi.URLParam(r, "id")
	id, err := uuid.Parse(raw)
	if err != nil {
		badRequest(w, r, "id inválido")
		return uuid.Nil, false
	}
	return id, true
}

func atoiDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}
