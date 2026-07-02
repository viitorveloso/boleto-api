# ---- build stage ----
FROM golang:1.23-alpine AS build
WORKDIR /src

# Cache de dependências
COPY go.mod go.sum* ./
RUN go mod download

# Código
COPY . .

# Binário estático, sem símbolos de debug (menor superfície de ataque)
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath -ldflags="-s -w" \
    -o /out/boleto-api ./cmd/api

# ---- runtime stage (distroless, sem shell) ----
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/boleto-api /app/boleto-api
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/boleto-api"]
