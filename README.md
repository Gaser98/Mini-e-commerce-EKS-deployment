# Mini E-Commerce API on AWS EKS

A production-oriented Go e-commerce backend and AWS EKS deployment designed to demonstrate sound database engineering, transactional inventory correctness under concurrency, least-privilege cloud infrastructure, and pragmatic DevOps/CI/CD practices — without over-engineering.

> **Single Source of Truth:** This README is maintained as the canonical reference for both humans and coding agents (see [AGENTS.md](./AGENTS.md)). For the full audit of what was reviewed and fixed on `main`, see [docs/review-findings.md](./docs/review-findings.md).

---

## Problem Statement

Small e-commerce prototypes often break under real production conditions: clients submit arbitrary order totals, concurrent checkouts oversell limited stock, schema changes drift without migrations, containers run as root, probes fail or are missing, and Terraform/CI pipelines hardcode account IDs and static credentials.

This repository delivers a complete, verified flow from local `docker compose` to AWS EKS + private RDS PostgreSQL 16, proving transactional correctness under concurrency and measuring real latency and throughput.

---

## Architecture

```mermaid
flowchart LR
    Client["Client / k6 / Frontend"] --> ELB["AWS LoadBalancer / ALB Ingress"]
    subgraph VPC["AWS VPC (10.50.0.0/16)"]
        subgraph Public["Public Subnets (2 AZs)"]
            ELB
            NAT["NAT Gateway"]
        end
        subgraph Private["Private Subnets (2 AZs)"]
            subgraph EKS["Amazon EKS 1.31 (2x t3.medium AL2023)"]
                Pod1["ecommerce-api Pod 1<br/>distroless non-root (UID 65532)<br/>/healthz /readyz /metrics"]
                Pod2["ecommerce-api Pod 2<br/>HPA (2..6) + PDB (minAvailable: 1)"]
            end
            RDS[("Amazon RDS PostgreSQL 16<br/>Encrypted gp3, Private SG<br/>Multi-AZ in prod")]
        end
    end
    ELB --> Pod1
    ELB --> Pod2
    Pod1 -->|"TLS + Pooled SQL Tx<br/>SELECT ... FOR UPDATE"| RDS
    Pod2 -->|"TLS + Pooled SQL Tx<br/>SELECT ... FOR UPDATE"| RDS
    Pod1 -.->|"IRSA (least-privilege)"| SM["AWS Secrets Manager<br/>(RDS + JWT Secrets)"]
    GHA["GitHub Actions CI/CD<br/>(OIDC, no static keys)"] -->|"Trivy Scan + Push"| ECR["Amazon ECR<br/>(Immutable Tags)"]
    ECR --> EKS
```

---

## Key Design Decisions & Trade-Offs

| Area | Decision | Trade-Off & Rationale |
|---|---|---|
| **Inventory & Orders** | Pessimistic row-level locking (`SELECT ... FOR UPDATE`) inside a SQL transaction, locking `product_id`s in ascending order | Guarantees zero overselling and eliminates lock-order deadlocks on multi-item orders. Slight lock contention on hot SKUs is acceptable at this scale and far simpler/safer than distributed locks or eventual consistency. |
| **Order Totals & Idempotency** | Server-side price calculation in integer cents + optional `Idempotency-Key` backed by a partial unique index `(user_id, idempotency_key)` | Prevents client price tampering and floating-point rounding drift; retries after network timeouts return the original order without double-decrementing stock. |
| **Database Hosting** | Managed **Amazon RDS PostgreSQL 16** in private subnets (Single-AZ `db.t4g.micro` in dev, Multi-AZ `db.t4g.small` + 7d backups in prod) | Compared to in-cluster PostgreSQL (StatefulSet/operator), RDS offloads automated backups, minor patching, storage autoscaling, and synchronous Multi-AZ failover at the cost of a small managed premium. |
| **Migrations** | Embedded versioned SQL files (`migrations/000001_initial_schema.up.sql`) tracked in `schema_migrations` (`AUTO_MIGRATE=true`) | Keeps the distroless container dependency-free while remaining versioned and idempotent. For large production teams with multi-replica rollouts, run migrations as a pre-upgrade Helm hook Job instead of on pod startup. |
| **Container** | Multi-stage build: pinned `golang:1.24.11-alpine3.21` → `gcr.io/distroless/static-debian12:nonroot` (UID 65532) | Minimal attack surface (no shell, no package manager), `readOnlyRootFilesystem: true`, and clean Trivy scans. |
| **Secrets on EKS** | Terraform generates random DB/JWT secrets in **AWS Secrets Manager** + scoped **IRSA** role (`secretsmanager:GetSecretValue` on only those 2 ARNs). Helm supports `externalSecrets.enabled=true` (ESO) or `false` (existing K8s Secret). | Avoids manual chicken-and-egg secret bootstrap and keeps lean/dev clusters deployable without requiring External Secrets Operator to be pre-installed, while enabling full ESO sync in staging/production. |
| **Networking Cost** | `single_nat_gateway = !var.is_production` | Saves ~$32/mo in dev/portfolio environments while preserving per-AZ NAT HA in production. |

---

## Repository Layout

```text
.
├── cmd/api/main.go               # Entrypoint: config, DB pool, migrations, slog, graceful shutdown
├── internal/
│   ├── config/config.go          # Env-based config with fail-fast validation
│   ├── db/                       # Queries, SQLStore (transactional PlaceOrder), embedded migrator
│   └── api/                      # Handlers, HS256 AuthMiddleware, Prometheus metrics, unit & integration tests
├── migrations/                   # Versioned SQL migrations + Go embed.FS
├── scripts/
│   ├── seed.sql                  # Optional sample catalog data
│   ├── smoke-test.sh             # End-to-end API, idempotency, and 10-way oversell concurrency test
│   └── loadtest.js               # k6 staged load test script
├── helm/ecommerce-api/           # Helm chart (Deployment, Service, HPA, PDB, Ingress, SA, ExternalSecret)
├── k8s/                          # Plain Kubernetes manifests (reference)
├── Infra/                        # Terraform (VPC, EKS 1.31, RDS PG16, Secrets Manager, IRSA, ECR, GitHub OIDC)
├── argocd/                       # ArgoCD staging & production Application manifests
├── observability/                # Prometheus & Grafana provisioning
├── .github/workflows/            # CI (lint, unit, PG16 integration, Trivy scan, optional OIDC deploy), CD, TF validate
├── docs/
│   ├── review-findings.md        # Detailed severity-ranked review of original repo
│   └── verification-evidence.md  # Captured CLI outputs from live AWS EKS + RDS run
├── Dockerfile                    # Multi-stage distroless non-root build
├── docker-compose.yml            # Local Postgres 16 + API stack
└── AGENTS.md                     # Pointer & rules for coding agents
```

---

## Quickstart

### 1. Run Locally with Docker Compose

```bash
docker compose up --build
# API + embedded migrations start automatically on http://localhost:8080
curl http://localhost:8080/healthz
curl http://localhost:8080/readyz

# Run end-to-end smoke + concurrency oversell test:
./scripts/smoke-test.sh http://localhost:8080
```

### 2. Run Tests Locally

```bash
# Unit tests (with race detector)
go vet ./...
go test ./... -race -count=1

# Integration + concurrency oversell tests (requires a running PostgreSQL instance)
export TEST_DATABASE_URL="postgres://ecommerce:localdev-change-me@localhost:5432/ecommerce?sslmode=disable"
export JWT_SECRET="test-only-jwt-value"
go test -tags=integration ./internal/api/ -v -race -count=1
```

### 3. Deploy to AWS EKS

```bash
# 1. Provision VPC, EKS 1.31, Private RDS PG16, Secrets Manager, IRSA, and ECR
cd Infra
terraform init
terraform apply

# 2. Build & push container image to ECR
ECR_URL="$(terraform output -raw ecr_repository_url)"
CLUSTER="$(terraform output -raw eks_cluster_name)"
IRSA_ARN="$(terraform output -raw api_irsa_role_arn)"
aws ecr get-login-password --region us-east-1 | docker login --username AWS --password-stdin "${ECR_URL%%/*}"
docker build -t "${ECR_URL}:v1" ..
docker push "${ECR_URL}:v1"

# 3. Configure kubeconfig, sync secret, and install Helm chart
aws eks update-kubeconfig --region us-east-1 --name "$CLUSTER"
kubectl create namespace ecommerce --dry-run=client -o yaml | kubectl apply -f -

DB_URL="$(aws secretsmanager get-secret-value --region us-east-1 --secret-id "$(terraform output -raw rds_secret_name)" --query SecretString --output text | jq -r '.connection_string')"
JWT_SEC="$(aws secretsmanager get-secret-value --region us-east-1 --secret-id "$(terraform output -raw jwt_secret_name)" --query SecretString --output text | jq -r '.jwt_secret')"
kubectl -n ecommerce create secret generic api-secrets \
  --from-literal=database_url="$DB_URL" \
  --from-literal=jwt_secret="$JWT_SEC" \
  --dry-run=client -o yaml | kubectl apply -f -

cd ..
helm upgrade --install ecommerce-api ./helm/ecommerce-api \
  --namespace ecommerce \
  --set image.repository="$ECR_URL" \
  --set image.tag="v1" \
  --set serviceAccount.annotations."eks\.amazonaws\.com/role-arn"="$IRSA_ARN" \
  --wait --timeout 5m
```

### 4. Tear Down Cleanly (Always Delete K8s LoadBalancers First)

```bash
helm uninstall ecommerce-api -n ecommerce
kubectl delete pvc,svc --all -n ecommerce --ignore-not-found
kubectl delete namespace ecommerce --ignore-not-found --wait=true
sleep 30 # allow AWS ELB / ENIs to detach

cd Infra
terraform destroy -auto-approve
```

---

## Verified Results (Live AWS EKS + Private RDS)

Measured on **2026-12-30** in `us-east-1` (2 EKS `t3.medium` nodes across 2 AZs, 2 API pods behind AWS LoadBalancer, private RDS `db.t4g.micro` PostgreSQL 16). Full sanitized CLI outputs are in [docs/verification-evidence.md](./docs/verification-evidence.md).

| Verification Check | Measured Result |
|---|---|
| Go Unit Tests (`-race`) | 5/5 test suites passed (`1.07s`) |
| Helm & Terraform Validation | `helm lint` 0 errors; `terraform validate` valid |
| Pod Security & Availability | 2/2 Running, 0 restarts, UID 65532, read-only rootfs, HPA `2..6`, PDB `minAvailable: 1` |
| Idempotent Order Retry | Same `Idempotency-Key` returned original Order ID `1`, stock unchanged |
| Concurrency Oversell Test | 10 parallel orders (qty=1) vs stock=3 → **3 created (`201`), 7 rejected (`409`), final stock = `0`** |
| k6 Load Test (50s, up to 25 VUs) | **11,811 requests**, **235.93 RPS**, **p50 15.85 ms**, **p95 19.32 ms**, **0.00% errors** |

---

## Cost Notes

| Component | Dev / Demo Config | Approx. Hourly Cost (`us-east-1`) |
|---|---|---|
| EKS Control Plane | 1 cluster | ~$0.10/hr |
| EC2 Worker Nodes | 2x `t3.medium` | ~$0.083/hr |
| NAT Gateway | 1x single NAT | ~$0.045/hr |
| Classic ELB / ALB | 1x LB | ~$0.025/hr |
| RDS PostgreSQL 16 | 1x `db.t4g.micro` Single-AZ | ~$0.016/hr |
| Secrets Manager + ECR | 2 secrets + 1 repo | < $0.01/hr |
| **Total (while running)** | | **~$0.27/hr (~$0.15 for a 30-min verification run)** |

Always run the teardown steps above when finished so no idle EKS, NAT, ELB, or RDS charges accrue.

---

## CI/CD (verified on GitHub)

PR #1 (`enhance/production-readiness`) checks, run on GitHub-hosted runners on 2026-12-31 (Cairo time, UTC+2):

| Run | Conclusion | Duration | What it proved |
|---|---|---|---|
| [CI at `497d9a3` (rerun)](https://github.com/Gaser98/Mini-e-commerce-EKS-deployment/actions/runs/52860383354) | failure | 1m 47s | Lint, unit and integration jobs passed; the image scan failed because `aquasecurity/trivy-action@0.28.0` does not resolve (the tag is `v0.28.0`). |
| [CI at `f378ea5`](https://github.com/Gaser98/Mini-e-commerce-EKS-deployment/actions/runs/52871762599) | failure | 1m 19s | `v0.28.0` itself depends on `aquasecurity/setup-trivy@v0.2.1`, whose tag no longer exists. Bumped to `trivy-action@v0.36.0`. |
| [CI at `c336eb1`](https://github.com/Gaser98/Mini-e-commerce-EKS-deployment/actions/runs/52872404940) | failure | 3m 20s | Trivy ran and found 50 fixable HIGH/CRITICAL findings in the Go binary (Go 1.24.11 stdlib, quic-go, x/crypto, x/net, x/text). Fixed by building with Go 1.27.5 and upgrading those modules. |
| [CI at `607e9b2`](https://github.com/Gaser98/Mini-e-commerce-EKS-deployment/actions/runs/52873340497) | **success** | 4m 24s | go vet, unit tests with race detector, Helm lint, PostgreSQL 16 integration tests, image build, and Trivy: clean, no HIGH/CRITICAL findings. The ECR/EKS deploy job skipped because `secrets.AWS_ROLE_ARN` is not set. |
| [Terraform fmt & validate at `607e9b2`](https://github.com/Gaser98/Mini-e-commerce-EKS-deployment/actions/runs/52873340465) | success | 25s | `terraform fmt -check` and `validate` pass. |

The PR is left open for the owner to merge.

## Limitations & Next Steps

- **TLS & ALB Ingress:** The live verification used a Kubernetes `Service` of type `LoadBalancer` (HTTP) to avoid installing the AWS Load Balancer Controller + ACM DNS validation for a short-lived test. The Helm chart includes an `ingress.yaml` template configured for AWS ALB Ingress when `ingress.enabled=true`.
- **RBAC for Product Catalog:** `POST /products` currently requires any authenticated JWT; adding an `admin` role claim in `users` and middleware is the next step for multi-tenant storefronts.
- **Database Migrations in Multi-Replica Rollouts:** `AUTO_MIGRATE=true` is convenient for dev and single-command boot, but production rollouts should run migrations in a pre-upgrade Kubernetes `Job` / Helm hook to avoid concurrent startup migration races.
- **CI OIDC Deployment:** GitHub Actions runs lint, unit tests, PostgreSQL 16 integration tests, Helm lint, and Trivy scanning on every PR. The ECR push & EKS deploy job skips gracefully when `secrets.AWS_ROLE_ARN` is unset.

---

## Agent Notes

- **Canonical docs:** `README.md` (this file) and `AGENTS.md`.
- **Critical invariants:** Never trust client-supplied order totals; keep inventory decrements inside `Store.PlaceOrder` with ascending `product_id` row locks; never commit AWS account IDs or secrets; delete K8s LoadBalancers/PVCs before `terraform destroy`.
- **Safe local validation:** `go vet ./... && go test ./... -race && helm lint helm/ecommerce-api && (cd Infra && terraform fmt -check -recursive && terraform init -backend=false && terraform validate)`.
