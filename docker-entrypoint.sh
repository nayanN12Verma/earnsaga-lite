#!/bin/sh
set -e

# Inject the public Google client ID at container start, so it does not need
# to be baked into the image (and Render can keep one Docker image reusable).
cat > /app/static/config.js <<EOF
window.__EARNSAGA_CONFIG__ = { googleClientID: "${GOOGLE_CLIENT_ID}" };
EOF

# Apply database migrations first (safe to run on every start), then the server.
migrate -path /app/migrations -database "$DATABASE_URL" up
exec /app/server
