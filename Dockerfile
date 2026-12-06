# One image for production: React build + Go API (the API also serves the UI,
# so everything lives on one origin and the session cookie needs no CORS tricks).

# --- 1. Build the React app ---
FROM node:20-alpine AS web
WORKDIR /web
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
# Vite bakes these in at build time. Empty API URL = same origin.
ARG VITE_GOOGLE_CLIENT_ID
ENV VITE_GOOGLE_CLIENT_ID=$VITE_GOOGLE_CLIENT_ID
ENV VITE_API_URL=""
RUN npm run build

# --- 2. Build the Go server ---
FROM golang:1.27-alpine AS api
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -o /out/server ./cmd/server

# --- 3. Small runtime image ---
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=api /out/server /app/server
COPY --from=web /web/dist /app/static
COPY backend/migrations /app/migrations
COPY --from=migrate/migrate:v4.17.1 /usr/local/bin/migrate /usr/local/bin/migrate
COPY docker-entrypoint.sh /app/docker-entrypoint.sh
RUN chmod +x /app/docker-entrypoint.sh
ENV STATIC_DIR=/app/static
EXPOSE 8080
ENTRYPOINT ["/app/docker-entrypoint.sh"]
