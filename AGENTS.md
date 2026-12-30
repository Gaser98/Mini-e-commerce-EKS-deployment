# Agent Guide

Read [README.md](./README.md) first — it is the single source of truth for architecture, local quickstart, EKS deploy/destroy commands, repo layout, test commands, verified metrics, and known limitations.

## Quick Rules for Coding Agents
- **Never commit secrets, AWS account IDs, or ARNs containing account numbers.** Run `gitleaks detect` before pushing.
- **Run checks before any PR:**
  ```bash
  go vet ./...
  go test ./... -race -count=1
  helm lint helm/ecommerce-api
  (cd Infra && terraform fmt -check -recursive && terraform init -backend=false && terraform validate)
  ```
- **Database changes** must be added as numbered `migrations/NNNNNN_<name>.up.sql` and `.down.sql` files (embedded via `migrations/embed.go`). Never mutate existing migrations.
- **Order writes** must stay inside `Store.PlaceOrder` with row-level `SELECT ... FOR UPDATE` locking sorted by `product_id` to prevent overselling and deadlocks.
- **AWS teardown order:** always delete Kubernetes LoadBalancers and PVCs before running `terraform destroy` so AWS ENIs/VPC teardown does not hang.
