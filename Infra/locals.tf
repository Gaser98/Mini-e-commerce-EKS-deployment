locals {
  env = var.environment

  common_tags = {
    Owner       = var.owner_tag
    Project     = var.project_tag
    Environment = local.env
    ManagedBy   = "terraform"
  }
}
