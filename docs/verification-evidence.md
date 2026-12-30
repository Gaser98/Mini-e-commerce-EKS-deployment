# Live Verification Evidence (AWS EKS + RDS PostgreSQL 16)

All measurements below were captured on **2026-12-30** against a live deployment in `us-east-1` provisioned from `Infra/` and deployed via `helm/ecommerce-api/`. AWS account IDs have been redacted as `<ACCOUNT_ID>`.

## 1. Local Unit Tests & Static Checks

```text
$ go vet ./... && go test ./... -race -v -count=1
=== RUN   TestHealthAndReadiness
--- PASS: TestHealthAndReadiness (0.00s)
=== RUN   TestLoginSuccessAndFailure
--- PASS: TestLoginSuccessAndFailure (0.04s)
=== RUN   TestProductValidationAndErrors
--- PASS: TestProductValidationAndErrors (0.00s)
=== RUN   TestPlaceOrderValidationAndConflict
--- PASS: TestPlaceOrderValidationAndConflict (0.00s)
=== RUN   TestAuthMiddlewareRejectsAlgNoneAndExpired
--- PASS: TestAuthMiddlewareRejectsAlgNoneAndExpired (0.00s)
PASS
ok  	db-design-project/internal/api	1.072s

$ helm lint helm/ecommerce-api
==> Linting helm/ecommerce-api
1 chart(s) linted, 0 chart(s) failed

$ (cd Infra && terraform fmt -check -recursive && terraform init -backend=false && terraform validate)
Success! The configuration is valid.
```

## 2. Live EKS Cluster State (2 AZs, HPA, PDB)

- Cluster: `mini-ecommerce-eks` (Kubernetes `v1.31.14-eks`, 2x `t3.medium` AL2023 nodes across `us-east-1a` and `us-east-1b`)
- Database: Private RDS PostgreSQL 16 (`db.t4g.micro`, `storage_encrypted = true`, `publicly_accessible = false`)
- Container: Distroless non-root (`gcr.io/distroless/static-debian12:nonroot`, UID `65532`, `readOnlyRootFilesystem: true`)

```text
$ kubectl -n ecommerce get deploy,po,svc,hpa,pdb -o wide
NAME                                          READY   UP-TO-DATE   AVAILABLE   AGE
deployment.apps/ecommerce-api-ecommerce-api   2/2     2            2           102s

NAME                                               READY   STATUS    RESTARTS   AGE    IP            NODE
pod/ecommerce-api-ecommerce-api-5466d5b9dd-5tqlq   1/1     Running   0          87s    10.50.2.99    ip-10-50-2-208.ec2.internal
pod/ecommerce-api-ecommerce-api-5466d5b9dd-r2m6b   1/1     Running   0          102s   10.50.1.130   ip-10-50-1-119.ec2.internal

NAME                                                              REFERENCE                                TARGETS              MINPODS   MAXPODS   REPLICAS
horizontalpodautoscaler.autoscaling/ecommerce-api-ecommerce-api   Deployment/ecommerce-api-ecommerce-api   cpu: <unknown>/70%   2         6         2

NAME                                                     MIN AVAILABLE   MAX UNAVAILABLE   ALLOWED DISRUPTIONS
poddisruptionbudget.policy/ecommerce-api-ecommerce-api   1               N/A               1
```

## 3. End-to-End Smoke, Idempotency & Concurrency Oversell Test

Executed `scripts/smoke-test.sh` against the live AWS LoadBalancer:

```text
1) Health & Readiness
{"status":"ok"}
{"status":"ready"}
2) Register & Login
{"email":"smoke-1798668921@example.com","full_name":"Smoke Tester","id":1}
Login OK (token acquired)
3) Create product with stock_quantity=5
  id=1, sku="SKU-SMOKE-1798668921", price="49.99", stock_quantity=5
4) Place order for quantity=2 (stock should drop 5 -> 3)
  order.id=1, status="confirmed", total="99.98" (server-computed)
Stock after first order: 3 (expected 3)
5) Idempotency retry returns same order without double-decrementing stock
Original order ID=1, Retry order ID=1
6) Concurrency oversell test: 10 parallel orders of qty=1 against remaining stock=3
Concurrent results: 201 Created=3 (expected 3), 409 Conflict=7 (expected 7), final stock=0 (expected 0)
7) Prometheus metrics check
ecommerce_orders_created_total 4
ecommerce_orders_rejected_total{reason="insufficient_stock"} 5
http_requests_total{method="GET",path="/healthz",status="200"} 6
http_requests_total{method="GET",path="/readyz",status="200"} 11
http_requests_total{method="POST",path="/orders",status="201"} 4
http_requests_total{method="POST",path="/orders",status="409"} 5
ALL SMOKE & CONCURRENCY CHECKS PASSED!
```

*(Note: Prometheus counters are per-pod; the scrape hit one of the two replicas while the 10 concurrent orders were load-balanced across both replicas.)*

## 4. k6 Load Test Results (Live AWS ELB -> 2 EKS Pods -> Private RDS)

Executed `k6 run scripts/loadtest.js` (50s staged ramp up to 25 VUs: 70% `GET /products`, 20% `GET /products/:id`, 10% authenticated `GET /orders`):

```text
     checks.........................: 100.00% 11811 out of 11811
     http_req_duration..............: avg=16.33ms min=11.2ms med=15.85ms max=464.76ms p(90)=17.14ms p(95)=19.32ms
     http_req_failed................: 0.00%   0 out of 11811
     http_reqs......................: 11811   235.926297/s
     vus............................: 1       min=1 max=24 (vus_max=25)
```

| Metric | Measured Value |
|---|---|
| Total Requests | 11,811 (50s) |
| Throughput | **235.93 req/s** |
| Latency p50 (median) | **15.85 ms** |
| Latency p90 | **17.14 ms** |
| Latency p95 | **19.32 ms** |
| Error Rate | **0.00%** (0 / 11,811) |
| Concurrency Oversell (10 parallel vs stock=3) | **3 created, 7 rejected (409), 0 oversold** |
