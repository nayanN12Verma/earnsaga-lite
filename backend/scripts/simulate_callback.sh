#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 3 || $# -gt 5 ]]; then
  echo "Usage: $0 USER_ID VALUE TOKEN [OFFER_ID] [GOAL_VALUE]" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BACKEND_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
if [[ -f "$BACKEND_DIR/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "$BACKEND_DIR/.env"
  set +a
fi

: "${PUBSCALE_SECRET_KEY:?Set PUBSCALE_SECRET_KEY in backend/.env first}"

USER_ID="$1"
VALUE="$2"
TOKEN="$3"
OFFER_ID="${4:-}"
GOAL_VALUE="${5:-}"
CALLBACK_URL="${PUBSCALE_CALLBACK_URL:-http://localhost:8080/api/callbacks/pubscale}"

INTEGER_VALUE="$(python3 - "$VALUE" <<'PY'
import sys
value = sys.argv[1]
integer = value.split(".", 1)[0].lstrip("0") or "0"
print(integer)
PY
)"

SIGNATURE="$(python3 - "$PUBSCALE_SECRET_KEY" "$USER_ID" "$INTEGER_VALUE" "$TOKEN" <<'PY'
import hashlib
import sys
secret, user_id, integer_value, token = sys.argv[1:]
print(hashlib.md5(f"{secret}.{user_id}.{integer_value}.{token}".encode()).hexdigest())
PY
)"

args=(
  --get "$CALLBACK_URL"
  --data-urlencode "user_id=$USER_ID"
  --data-urlencode "value=$VALUE"
  --data-urlencode "token=$TOKEN"
  --data-urlencode "signature=$SIGNATURE"
)
if [[ -n "$OFFER_ID" ]]; then
  args+=(--data-urlencode "offer_id=$OFFER_ID")
fi
if [[ -n "$GOAL_VALUE" ]]; then
  args+=(--data-urlencode "goal_value=$GOAL_VALUE")
fi

curl --fail-with-body -sS "${args[@]}"
printf '\n'
