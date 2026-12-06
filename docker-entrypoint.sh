#!/bin/sh
set -e

# Apply database migrations first (safe to run on every start), then the server.
migrate -path /app/migrations -database "$DATABASE_URL" up
exec /app/server
