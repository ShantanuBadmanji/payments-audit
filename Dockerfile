# syntax=docker/dockerfile:1
#
# One image, one process: the Go server serves the API and the built web
# app on the same origin. TLS is the host's job (Render terminates it), so
# there is no nginx or Caddy.
#
#   docker build -t pams .
#   docker run --rm -p 8080:8080 --env-file server/.env -e APP_ENV=production -e COOKIE_SECURE=false pams

# ---- web: build the React app ----
FROM node:24-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# ---- server: build the binaries with the web app embedded ----
FROM golang:1.27-alpine AS server
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /web/dist ./internal/webui/dist
ENV CGO_ENABLED=0
RUN go build -trimpath -tags embedui -ldflags="-s -w" -o /out/pams-api ./cmd/api \
 && go build -trimpath -ldflags="-s -w" -o /out/pamsctl ./cmd/pamsctl

# ---- runtime: a small base with a shell, so Render's pre-deploy step and
# its web Shell can run pamsctl; the server itself runs as a non-root user ----
FROM alpine:3.22
RUN adduser -D -H -u 10001 pams
WORKDIR /app
COPY --from=server /out/ /app/
ENV APP_ENV=production PATH=/app:$PATH
# Listens on $APP_PORT, else $PORT (set by Render), else 8080.
EXPOSE 8080
USER pams
# CMD, not ENTRYPOINT: a command given to the container (e.g. `pamsctl
# upgrade`) replaces the server instead of becoming its arguments.
CMD ["pams-api"]
