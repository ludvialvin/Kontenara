# syntax=docker/dockerfile:1

# ---------- build stage ----------
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/src ./src
COPY internal/ui/templates ../internal/ui/templates
COPY internal/ui/assets ../internal/ui/assets
RUN npm run build:css

FROM golang:1.26-alpine AS build
WORKDIR /src
RUN apk add --no-cache ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/internal/ui/assets/app.css ./internal/ui/assets/app.css
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/kontenara ./cmd/server

# ---------- runtime stage ----------
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata wget && adduser -D -u 10001 app
WORKDIR /app
COPY --from=build /out/kontenara /usr/local/bin/kontenara
# Tailwind CSS hasil build ikut di-embed ke biner; salin juga cadangan untuk referensi.
COPY --from=web /src/internal/ui/assets/app.css /app/app.css
RUN mkdir -p /app/uploads /app/data && chown -R app:app /app
USER app
ENV ADDR=:8080 \
    DB_HOST=mysql \
    DB_PORT=3306 \
    DB_NAME=kontenara \
    DB_USER=root \
    DB_PASSWORD=mysql \
    UPLOAD_DIR=/app/uploads \
    COOKIE_SECURE=false
EXPOSE 8080
VOLUME ["/app/uploads", "/app/data"]
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/login || exit 1
ENTRYPOINT ["kontenara"]
