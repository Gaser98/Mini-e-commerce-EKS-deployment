output "vpc_id" {
  description = "VPC ID"
  value       = module.vpc.vpc_id
}

output "eks_cluster_name" {
  description = "EKS cluster name"
  value       = module.eks.cluster_name
}

output "eks_cluster_endpoint" {
  description = "EKS API endpoint"
  value       = module.eks.cluster_endpoint
}

output "rds_endpoint" {
  description = "Private RDS PostgreSQL endpoint"
  value       = aws_db_instance.postgres.address
}

output "rds_secret_name" {
  description = "Secrets Manager secret name holding RDS credentials"
  value       = aws_secretsmanager_secret.rds.name
}

output "jwt_secret_name" {
  description = "Secrets Manager secret name holding JWT signing secret"
  value       = aws_secretsmanager_secret.jwt.name
}

output "api_irsa_role_arn" {
  description = "IRSA role ARN for the ecommerce-api ServiceAccount"
  value       = module.api_irsa.iam_role_arn
}

output "frontend_url" {
  description = "CloudFront URL if enable_frontend_cdn=true"
  value       = var.enable_frontend_cdn ? "https://${aws_cloudfront_distribution.frontend[0].domain_name}" : null
}
