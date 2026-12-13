# =============================================================================
# Input Variables (Shared across staging and production environments)
# =============================================================================

variable "project_name" {
  description = "Project identifier used for resource naming and tagging."
  type        = string
  default     = "devops-task"
}

variable "environment" {
  description = "Target deployment environment (staging or production)."
  type        = string

  validation {
    condition     = contains(["staging", "production"], var.environment)
    error_message = "Environment must be either 'staging' or 'production'."
  }
}

variable "aws_region" {
  description = "AWS region to deploy infrastructure into."
  type        = string
  default     = "us-east-1"
}

variable "instance_type" {
  description = "EC2 instance type (t3.micro is AWS Free Tier eligible)."
  type        = string
  default     = "t3.micro"
}

variable "app_port" {
  description = "HTTP port exposed by the containerized application."
  type        = number
  default     = 8080
}

variable "allowed_cidr_blocks" {
  description = "CIDR blocks allowed to reach the application port."
  type        = list(string)
  default     = ["0.0.0.0/0"]
}

variable "log_retention_days" {
  description = "CloudWatch Logs retention period in days."
  type        = number
  default     = 14
}

variable "image_tag" {
  description = "Initial container image tag to deploy on EC2 bootstrap."
  type        = string
  default     = "v1.0.0"
}
