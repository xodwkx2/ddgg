# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/agent-relay ./cmd/agent-relay

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/agent-relay /agent-relay

EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/agent-relay"]
