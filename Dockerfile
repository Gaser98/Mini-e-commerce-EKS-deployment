# ----------------------------
# Build stage (pinned Go 1.27.5 on Alpine 3.24; patched standard library)
# ----------------------------
FROM golang:1.27.5-alpine3.24 AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY migrations/ ./migrations/

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64     go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# ----------------------------
# Runtime stage (distroless nonroot: UID 65532, ca-certificates included, no shell)
# ----------------------------
FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app

COPY --from=builder /out/api /app/api
COPY --chown=65532:65532 frontend/ /app/frontend/

EXPOSE 8080
USER 65532:65532

ENTRYPOINT ["/app/api"]
