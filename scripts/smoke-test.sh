#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${1:?Usage: $0 <base-url>}"
TS="$(date +%s)"
EMAIL="smoke-${TS}@example.com"
PASS="SmokePass123!"

echo "1) Health & Readiness"
curl -fsS "${BASE_URL}/healthz" && echo ""
curl -fsS "${BASE_URL}/readyz" && echo ""

echo "2) Register & Login"
curl -fsS -X POST "${BASE_URL}/register" \
  -H "Content-Type: application/json" \
  -d "{\"email\":\"${EMAIL}\",\"full_name\":\"Smoke Tester\",\"password\":\"${PASS}\"}" && echo ""

TOKEN="$(curl -fsS -X POST "${BASE_URL}/login" \
  -H "Content-Type: application/json" \
  -d "{\"email\":\"${EMAIL}\",\"password\":\"${PASS}\"}" | jq -r '.access_token')"
test -n "$TOKEN" && test "$TOKEN" != "null"
echo "Login OK (token acquired)"

echo "3) Create product with stock_quantity=5"
PROD_JSON="$(curl -fsS -X POST "${BASE_URL}/products" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer ${TOKEN}" \
  -d "{\"sku\":\"SKU-SMOKE-${TS}\",\"name\":\"Cloud Widget\",\"description\":\"Verified on EKS\",\"price\":49.99,\"stock_quantity\":5}")"
echo "$PROD_JSON" | jq .
PROD_ID="$(echo "$PROD_JSON" | jq -r '.id')"

echo "4) Place order for quantity=2 (stock should drop 5 -> 3)"
ORDER_JSON="$(curl -fsS -X POST "${BASE_URL}/orders" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Idempotency-Key: idem-${TS}-1" \
  -d "{\"items\":[{\"product_id\":${PROD_ID},\"quantity\":2}]}")"
echo "$ORDER_JSON" | jq .
STOCK_MID="$(curl -fsS "${BASE_URL}/products/${PROD_ID}" | jq -r '.stock_quantity')"
echo "Stock after first order: ${STOCK_MID} (expected 3)"
test "$STOCK_MID" = "3"

echo "5) Idempotency retry returns same order without double-decrementing stock"
RETRY_ID="$(curl -fsS -X POST "${BASE_URL}/orders" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Idempotency-Key: idem-${TS}-1" \
  -d "{\"items\":[{\"product_id\":${PROD_ID},\"quantity\":2}]}" | jq -r '.order.id')"
ORIG_ID="$(echo "$ORDER_JSON" | jq -r '.order.id')"
echo "Original order ID=${ORIG_ID}, Retry order ID=${RETRY_ID}"
test "$ORIG_ID" = "$RETRY_ID"

echo "6) Concurrency oversell test: 10 parallel orders of qty=1 against remaining stock=3"
TMPDIR="$(mktemp -d)"
for i in $(seq 1 10); do
  curl -sS -o /dev/null -w "%{http_code}\n" -X POST "${BASE_URL}/orders" \
    -H "Content-Type: application/json" \
    -H "Authorization: Bearer ${TOKEN}" \
    -d "{\"items\":[{\"product_id\":${PROD_ID},\"quantity\":1}]}" > "${TMPDIR}/${i}.code" &
done
wait
CREATED="$(grep -h '^201$' "${TMPDIR}"/*.code | wc -l | tr -d ' ')"
CONFLICT="$(grep -h '^409$' "${TMPDIR}"/*.code | wc -l | tr -d ' ')"
rm -rf "$TMPDIR"
STOCK_END="$(curl -fsS "${BASE_URL}/products/${PROD_ID}" | jq -r '.stock_quantity')"
echo "Concurrent results: 201 Created=${CREATED} (expected 3), 409 Conflict=${CONFLICT} (expected 7), final stock=${STOCK_END} (expected 0)"
test "$CREATED" = "3"
test "$CONFLICT" = "7"
test "$STOCK_END" = "0"

echo "7) Prometheus metrics check"
curl -fsS "${BASE_URL}/metrics" | grep -E '^(ecommerce_orders_created_total|ecommerce_orders_rejected_total|http_requests_total)' | head -n 10
echo "ALL SMOKE & CONCURRENCY CHECKS PASSED!"
