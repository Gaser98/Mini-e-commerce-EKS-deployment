variable "aws_region" {
  description = "AWS region for all resources"
  type        = string
  default     = "us-east-1"
}

variable "azs" {
  description = "Availability zones"
  type        = list(string)
  default     = ["us-east-1a", "us-east-1b"]
}

variable "vpc_cidr" {
  description = "VPC CIDR block (non-overlapping with other account workloads)"
  type        = string
  default     = "10.50.0.0/16"
}

variable "environment" {
  description = "Deployment environment name (e.g., dev, staging, production)"
  type        = string
  default     = "dev"
}

variable "is_production" {
  description = "Enable production HA and deletion protection settings (Multi-AZ RDS, final snapshots, 30d secret recovery)"
  type        = bool
  default     = false
}

variable "owner_tag" {
  description = "Owner tag applied to all AWS resources"
  type        = string
  default     = "gaser-portfolio"
}

variable "project_tag" {
  description = "Project tag applied to all AWS resources"
  type        = string
  default     = "mini-ecommerce-eks"
}

variable "cluster_name" {
  description = "EKS cluster name"
  type        = string
  default     = "mini-ecommerce-eks"
}

variable "eks_version" {
  description = "EKS Kubernetes version"
  type        = string
  default     = "1.31"
}

variable "cluster_endpoint_public_access_cidrs" {
  description = "CIDR blocks allowed to reach the EKS public API endpoint (restrict to VPN/office CIDR in production)"
  type        = list(string)
  default     = ["0.0.0.0/0"]
}

variable "node_instance_types" {
  description = "EC2 instance types for the EKS managed node group"
  type        = list(string)
  default     = ["t3.medium"]
}

variable "node_desired_size" {
  description = "Desired worker node count"
  type        = number
  default     = 2
}

variable "db_name" {
  description = "PostgreSQL database name"
  type        = string
  default     = "ecommerce"
}

variable "db_username" {
  description = "PostgreSQL master username"
  type        = string
  default     = "ecommerce_admin"
}

variable "db_instance_class" {
  description = "RDS instance class (cost-aware default db.t4g.micro for non-prod)"
  type        = string
  default     = "db.t4g.micro"
}

variable "ecr_repo_name" {
  description = "ECR repository name"
  type        = string
  default     = "mini-ecommerce-api"
}

variable "ecr_force_delete" {
  description = "Allow deleting ECR repository even when it contains images (set false in production)"
  type        = bool
  default     = true
}

variable "k8s_namespace" {
  description = "Kubernetes namespace where the API runs (used for IRSA trust policy)"
  type        = string
  default     = "ecommerce"
}

variable "k8s_service_account" {
  description = "Kubernetes ServiceAccount name for the API (used for IRSA trust policy)"
  type        = string
  default     = "ecommerce-api"
}

variable "github_repo" {
  description = "GitHub repository allowed to assume the OIDC CI/CD role (owner/repo)"
  type        = string
  default     = "Gaser98/Mini-e-commerce-EKS-deployment"
}

variable "enable_github_oidc" {
  description = "Create the IAM role for GitHub Actions OIDC"
  type        = bool
  default     = true
}

variable "create_github_oidc_provider" {
  description = "Create the account-wide GitHub OIDC IAM provider (set false if your AWS account already has one)"
  type        = bool
  default     = false
}

variable "enable_frontend_cdn" {
  description = "Provision S3 + CloudFront distribution for static frontend assets"
  type        = bool
  default     = false
}
