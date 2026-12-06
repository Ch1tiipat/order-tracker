#!/usr/bin/env bash
# Smoke test: proves that orders-api, orders-worker, MongoDB, Redis and Kafka
# work together, using HTTP only. Run it from Git Bash after
# "docker compose up -d --build --wait":
#
#   bash scripts/smoke-test.sh
#
# Exit 0 = every step passed. Exit 1 = a step failed; the failed step is printed.
# It never reads .env and never prints a password.
# It leaves one test order (sku SMOKE-TEST) in MongoDB on purpose.
#
# Optional environment variables:
#   SMOKE_API_URL       default http://127.0.0.1:8080
#   SMOKE_WORKER_URL    default http://127.0.0.1:8081
#   SMOKE_POLL_TIMEOUT  default 40 (whole seconds to wait for "processed", step c)

set -u

API_URL="${SMOKE_API_URL:-http://127.0.0.1:8080}"
WORKER_URL="${SMOKE_WORKER_URL:-http://127.0.0.1:8081}"
POLL_TIMEOUT="${SMOKE_POLL_TIMEOUT:-40}"
POLL_INTERVAL_SECONDS=0.5

# A 24-hex id with the right format that no real order has (step e).
MISSING_ORDER_ID=000000000000000000000000

# Every request has a timeout, so the script never hangs silently.
# --max-time 5 is longer than KAFKA_TIMEOUT (2s), the slowest normal POST.
CURL_OPTIONS=(--silent --show-error --connect-timeout 2 --max-time 5)

tmp_dir="$(mktemp -d)"
trap 'rm -rf "$tmp_dir"' EXIT
headers_file="$tmp_dir/headers"
body_file="$tmp_dir/body"

pass() { echo "[$1] ผ่าน: $2"; }
fail() {
  echo "[$1] ล้ม: $2" >&2
  exit 1
}

# request METHOD URL [JSON_BODY]
# Saves the response headers and body to files and the status code in
# $http_code. Returns curl's exit code (0 = got an HTTP answer, any status).
request() {
  local method="$1" url="$2" json_body="${3:-}"
  local args=("${CURL_OPTIONS[@]}" -X "$method" -D "$headers_file" -o "$body_file" -w '%{http_code}')
  if [ -n "$json_body" ]; then
    args+=(-H 'Content-Type: application/json' --data "$json_body")
  fi
  : >"$headers_file"
  : >"$body_file"
  http_code="$(curl "${args[@]}" "$url")"
}

# header_value NAME: the value of a response header, without the trailing \r
# that HTTP puts at the end of every header line.
header_value() {
  tr -d '\r' <"$headers_file" | grep -i "^$1:" | tail -n 1 | sed 's/^[^:]*:[[:space:]]*//'
}

# json_string_field NAME: the value of "NAME":"value" in the body.
# Limitation: plain grep/sed, not a JSON parser (jq is not in Git Bash).
# It works because Go's encoding/json writes compact JSON with no spaces.
json_string_field() {
  grep -o "\"$1\":\"[^\"]*\"" "$body_file" | head -n 1 | sed 's/^.*:"\(.*\)"$/\1/'
}

if ! [[ "$POLL_TIMEOUT" =~ ^[0-9]+$ ]] || [ "$POLL_TIMEOUT" -eq 0 ]; then
  fail "setup" "SMOKE_POLL_TIMEOUT ต้องเป็นจำนวนเต็มวินาทีที่มากกว่า 0 (ได้ '$POLL_TIMEOUT')"
fi

# --- Step 0: is anything listening? -----------------------------------------
for base_url in "$API_URL" "$WORKER_URL"; do
  if ! request GET "$base_url/healthz"; then
    fail "0" "ต่อ $base_url ไม่ได้ ให้รัน \"docker compose up -d --build --wait\" ก่อน (ถ้ารันแล้ว ดู \"docker compose ps\")"
  fi
  if [ "$http_code" != 200 ]; then
    fail "0" "$base_url/healthz ได้ $http_code ไม่ใช่ 200"
  fi
done
pass "0" "api และ worker ตอบ /healthz"

# --- Step a: both programs can reach MongoDB --------------------------------
for base_url in "$API_URL" "$WORKER_URL"; do
  if ! request GET "$base_url/readyz"; then
    fail "a" "เรียก $base_url/readyz ไม่สำเร็จ"
  fi
  if [ "$http_code" != 200 ]; then
    fail "a" "$base_url/readyz ได้ $http_code ไม่ใช่ 200 (ต่อ MongoDB ไม่ได้? ดู \"docker compose logs\")"
  fi
done
pass "a" "/readyz ของ api และ worker ได้ 200 (ต่อ MongoDB ได้)"

# --- Step b: create an order -------------------------------------------------
order_json='{"items":[{"sku":"SMOKE-TEST","qty":1,"unitPriceSatang":100}]}'
if ! request POST "$API_URL/orders" "$order_json"; then
  fail "b" "POST /orders ไม่สำเร็จ"
fi
if [ "$http_code" != 201 ]; then
  fail "b" "POST /orders ได้ $http_code ไม่ใช่ 201"
fi
location="$(header_value Location)"
if ! [[ "$location" =~ ^/orders/([0-9a-f]{24})$ ]]; then
  fail "b" "header Location ผิดรูปแบบ: '$location'"
fi
order_id="${BASH_REMATCH[1]}"
body_id="$(json_string_field id)"
if [ "$body_id" != "$order_id" ]; then
  fail "b" "id ใน body ('$body_id') ไม่ตรงกับ Location ('$order_id')"
fi
pass "b" "POST /orders ได้ 201, Location: $location"

# --- Step c: Kafka -> orders-worker -> MongoDB --------------------------------
# Poll until the worker has changed the order to "processed".
# Why the default is 40s and not a few seconds: a GET can read "pending"
# from MongoDB, the worker then updates the order and deletes the Redis key,
# and only after that the GET writes "pending" into Redis. That stale value
# can stay for up to CACHE_TTL (30s by default, see README "stale cache"),
# so the timeout must be longer than CACHE_TTL. 40 = 30 + a margin chosen
# by hand, not measured.
deadline=$(($(date +%s) + POLL_TIMEOUT))
order_status=""
last_x_cache=""
last_code=""
while :; do
  if request GET "$API_URL/orders/$order_id"; then
    last_code="$http_code"
    if [ "$http_code" = 200 ]; then
      order_status="$(json_string_field status)"
      last_x_cache="$(header_value X-Cache)"
      if [ "$order_status" = processed ]; then
        break
      fi
    fi
  fi
  if [ "$(date +%s)" -ge "$deadline" ]; then
    fail "c" "order $order_id ยังไม่เป็น processed หลัง ${POLL_TIMEOUT}s (status ล่าสุด '${order_status:-?}', HTTP ${last_code:-?}) ตรวจ kafka และ orders-worker ด้วย \"docker compose ps\" และ \"docker compose logs orders-worker\""
  fi
  sleep "$POLL_INTERVAL_SECONDS"
done
pass "c" "order เป็น processed (Kafka -> worker -> MongoDB ทำงาน)"

# --- Step d: Redis cache ------------------------------------------------------
# This step must come after step c. Before the worker finishes, it deletes
# the Redis key at any moment, so a MISS-then-HIT check could fail at random.
#
# We need to see a MISS followed directly by a HIT. The last response of
# step c counts as the first one:
#   - The first response that said "processed" came from MongoDB (MISS),
#     because before that Redis could only hold "pending". That MISS wrote
#     "processed" into Redis.
#   - The worker deletes the key right after its update. If that delete
#     arrived after our GET, the next GET is another MISS (and writes the key
#     again), and the one after it is the HIT.
# So a few GETs are enough; 5 leaves room for a duplicate event deleting the
# key once more. BYPASS means orders-api could not use Redis at all.
previous_x_cache="$last_x_cache"
saw_miss_then_hit=no
for attempt in 1 2 3 4 5; do
  if ! request GET "$API_URL/orders/$order_id"; then
    fail "d" "GET /orders/$order_id ไม่สำเร็จ"
  fi
  if [ "$http_code" != 200 ]; then
    fail "d" "GET /orders/$order_id ได้ $http_code ไม่ใช่ 200"
  fi
  current_x_cache="$(header_value X-Cache)"
  if [ "$current_x_cache" = BYPASS ] || [ "$previous_x_cache" = BYPASS ]; then
    fail "d" "X-Cache เป็น BYPASS ไม่ใช่ HIT: orders-api ใช้ Redis ไม่ได้ (Redis ล่มหรือ timeout ดู \"docker compose ps redis\")"
  fi
  if [ "$previous_x_cache" = MISS ] && [ "$current_x_cache" = HIT ]; then
    saw_miss_then_hit=yes
    break
  fi
  previous_x_cache="$current_x_cache"
done
if [ "$saw_miss_then_hit" != yes ]; then
  fail "d" "ไม่เห็น X-Cache MISS ตามด้วย HIT ใน 5 ครั้ง (ค่าล่าสุด '${current_x_cache:-?}')"
fi
pass "d" "X-Cache เป็น MISS แล้ว HIT (Redis ทำงาน)"

# --- Step e: unknown id --------------------------------------------------------
if ! request GET "$API_URL/orders/$MISSING_ORDER_ID"; then
  fail "e" "GET /orders/$MISSING_ORDER_ID ไม่สำเร็จ"
fi
if [ "$http_code" != 404 ]; then
  fail "e" "GET /orders/$MISSING_ORDER_ID ได้ $http_code ไม่ใช่ 404"
fi
pass "e" "id ที่ไม่มีอยู่ได้ 404"

echo "ผ่านครบทุกขั้น (order ทดสอบ $order_id ยังอยู่ใน MongoDB)"
exit 0
