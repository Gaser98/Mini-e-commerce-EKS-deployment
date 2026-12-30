# Remote state backend template (S3 + native lockfile, Terraform >= 1.10).
#
# By default, local state is used so "terraform init" works out of the box.
# For team/CI deployments, uncomment the backend block below and pass your
# bucket details via -backend-config=backend.hcl (never commit account IDs):
#
# terraform {
#   backend "s3" {
#     key          = "mini-ecommerce-eks/terraform.tfstate"
#     region       = "us-east-1"
#     encrypt      = true
#     use_lockfile = true
#   }
# }
