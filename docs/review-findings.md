# Production Readiness Review Findings

This review documents the defects found on `main` prior to the `enhance/production-readiness` pull request, prioritized by severity.

## Critical / High

1. **Client-controlled order totals & race-condition overselling (Correctness / Security)**
   - `POST /orders` accepted a raw `total` float from the client, never looked up product prices, never created `order_items`, never tracked or decremented inventory, and ran outside a database transaction.
   - **Fix:** Added `products.stock_quantity` with `CHECK (stock_quantity >= 0)` and implemented `Store.PlaceOrder` using a PostgreSQL transaction with row-level `SELECT ... FOR UPDATE` locks sorted ascending by `product_id` (deadlock-free), server-side price calculation in integer cents, and optional `Idempotency-Key` deduplication.

2. **Hardcoded AWS Account IDs across manifests, Terraform backend, CI/CD, and README (Security / Hygiene)**
   - A 12-digit AWS account ID was hardcoded in 12 places (`helm/ecommerce-api/values.yaml`, `k8s/api-deployment.yaml`, `Infra/backend.tf`, `.github/workflows/{ci,cd,tf-plan,cleanup}.yml`, `README.md`).
   - **Fix:** Replaced all hardcoded account IDs with placeholders, dynamic `aws-actions/amazon-ecr-login` outputs, and `${{ secrets.AWS_ROLE_ARN }}`.

3. **JWT authentication vulnerabilities (Security)**
   - `AuthMiddleware` did not restrict signing algorithms (vulnerable to `alg: none` / algorithm confusion), panicked on missing/non-numeric `sub` claims, and silently signed/verified tokens with an empty secret when `JWT_SECRET` was unset.
   - **Fix:** Enforced `jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()})`, required `JWT_SECRET` (>= 16 chars) at startup in `internal/config`, and safely validated claims.

4. **Broken Kubernetes probes (Reliability)**
   - `helm/ecommerce-api/values.yaml` configured readiness and liveness probes at `/health/ready` and `/health/live`, neither of which existed in the Go API (causing immediate CrashLoopBackOff on deploy).
   - **Fix:** Added `/healthz` (aliased `/health/live`) and DB-backed `/readyz` (aliased `/health/ready`) with a 2s ping timeout.

5. **Schema drift & missing constraints/indexes (DB Design)**
   - `schema_postgres.sql` was missing `users.password_hash` (required by `handlers.go`), `products.stock_quantity`, `CHECK` constraints, foreign-key indexes, `ON DELETE` actions, and versioned migrations.
   - **Fix:** Created versioned embedded migrations (`migrations/000001_initial_schema.{up,down}.sql`), added `CHECK` constraints, composite/FK/partial indexes, and an idempotent Go migration runner (`AUTO_MIGRATE=true`).

6. **Broken Terraform apply & wrong IRSA/OIDC wiring (IaC / Security)**
   - `Infra/main.tf` had literal `"MY_IP/32"` in `cluster_endpoint_public_access_cidrs`, EOL EKS `1.29`, missing VPC ELB subnet tags, and `api_irsa` attached `AmazonRDSReadOnlyAccess` to the wrong ServiceAccount (`default:api`) instead of scoped Secrets Manager read on `ecommerce:ecommerce-api`.
   - `Infra/github-oidc.tf` targeted the wrong repo (`Gaser98/db-design-project`) and unconditionally created the account-wide GitHub OIDC provider (failing if one already existed).
   - **Fix:** Upgraded to EKS `1.31`, added provider `default_tags`, VPC ELB tags, auto-generated Secrets Manager secrets (eliminating manual chicken-and-egg bootstrap), least-privilege IRSA policy, configurable OIDC provider lookup, and fixed `argocd/*.yaml` repo URLs.

## Medium

7. **Container running as root & unpinned base images (Security)**
   - `Dockerfile` ran as root on `alpine:3.19` without `.dockerignore`.
   - **Fix:** Multi-stage build pinned to `golang:1.24.11-alpine3.21` -> `gcr.io/distroless/static-debian12:nonroot` (`USER 65532:65532`) with `.dockerignore`.

8. **Missing graceful shutdown, HTTP timeouts, DB pooling, and structured logs (Reliability / Operability)**
   - `cmd/api/main.go` used bare `router.Run(":8080")`, default unbounded DB pool, no startup ping, and leaked raw DB error strings in `GET /products`.
   - **Fix:** Added `http.Server` timeouts, `SIGTERM` graceful shutdown (15s drain), explicit DB pool tuning, structured JSON `log/slog` access logs with `X-Request-ID`, and sanitized error responses.

9. **Kubernetes production resilience gaps (Reliability)**
   - Missing `HorizontalPodAutoscaler`, `PodDisruptionBudget`, pod/container `securityContext`, and optional ALB `Ingress`; `topologySpreadConstraints` used `DoNotSchedule`.
   - **Fix:** Added HPA, PDB, non-root read-only rootfs `securityContext`, optional ALB Ingress, and `ScheduleAnyway` topology spread.

10. **Broken root utility & PR CI blocked without AWS secrets (Hygiene / CI)**
    - `genhash.go` had a syntax error (`#` comment) and hardcoded `<PASSWORD>`.
    - `.github/workflows/ci.yml` failed on every PR without AWS credentials.
    - **Fix:** Removed `genhash.go` (replaced by `POST /register`), and made AWS push/deploy steps skip gracefully when `secrets.AWS_ROLE_ARN` is unset while keeping lint, unit tests, PostgreSQL integration tests, Helm lint, and Trivy container scanning active on every PR.
