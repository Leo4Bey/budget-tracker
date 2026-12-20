FROM golang:1.27-alpine AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/bibutce-api ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/bibutce-worker ./cmd/worker

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -H -u 10001 appuser
WORKDIR /app

ENV TZ=Europe/Istanbul

COPY --from=builder /out/bibutce-api ./bibutce-api
COPY --from=builder /out/bibutce-worker ./bibutce-worker
COPY --from=builder /app/web ./web

USER appuser
EXPOSE 8080
CMD ["./bibutce-api"]
