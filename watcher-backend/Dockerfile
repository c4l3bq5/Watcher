FROM golang:alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o watcher-server ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -u 10001 watcher \
 && mkdir -p /app/data/apks \
 && chown -R watcher:watcher /app

WORKDIR /app
# APK_STORAGE_DIR por defecto: el volumen de Railway montado en /app/data
# debe ser escribible por el usuario 'watcher' (uid 10001).
ENV APK_STORAGE_DIR=/app/data/apks
COPY --from=builder /app/watcher-server /app/watcher-server
USER watcher
EXPOSE 8080
CMD ["/app/watcher-server"]