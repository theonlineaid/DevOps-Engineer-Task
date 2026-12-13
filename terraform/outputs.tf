# =============================================================================
# Terraform Outputs
# =============================================================================

output "ec2_instance_id" {
  description = "EC2 Instance ID (used by GitHub Actions SSM deployment)."
  value       = aws_instance.app.id
}

output "ec2_public_ip" {
  description = "Public IP address of the EC2 instance."
  value       = aws_instance.app.public_ip
}

output "app_url" {
  description = "URL to access the deployed application."
  value       = "http://${aws_instance.app.public_ip}:${var.app_port}"
}

output "ecr_repository_url" {
  description = "Amazon ECR repository URL for pushing container images."
  value       = aws_ecr_repository.app.repository_url
}

output "cloudwatch_log_group_name" {
  description = "CloudWatch Log Group receiving container logs."
  value       = aws_cloudwatch_log_group.app.name
}
