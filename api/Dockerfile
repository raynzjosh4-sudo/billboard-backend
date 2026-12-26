# Multi-stage Dockerfile — works identically on Render and Google Cloud Run
FROM golang:1.27-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/billboard-api ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=builder /out/billboard-api /app/billboard-api

ENV PORT=8080
ENV ENV=production
EXPOSE 8080

ENTRYPOINT ["/app/billboard-api"]
