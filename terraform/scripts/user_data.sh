#!/usr/bin/env bash
# =============================================================================
# EC2 Bootstrap Script (User Data)
# Installs Docker, authenticates with Amazon ECR using the EC2 IAM Role,
# and starts the application container with CloudWatch Logs shipping.
# =============================================================================
set -euo pipefail

AWS_REGION="${aws_region}"
ECR_REPO_URL="${ecr_repo_url}"
IMAGE_TAG="${image_tag}"
APP_PORT="${app_port}"
ENVIRONMENT="${environment}"
LOG_GROUP_NAME="${log_group_name}"
CONTAINER_NAME="devops-task-app"

# Install Docker on Amazon Linux 2023
dnf update -y
dnf install -y docker
systemctl enable --now docker

# Authenticate Docker to Amazon ECR using IAM instance profile credentials
ECR_REGISTRY="$${ECR_REPO_URL%%/*}"
aws ecr get-login-password --region "$${AWS_REGION}" | \
  docker login --username AWS --password-stdin "$${ECR_REGISTRY}"

# Pull image (falls back gracefully if image hasn't been pushed to ECR yet)
if docker pull "$${ECR_REPO_URL}:$${IMAGE_TAG}"; then
  docker run -d \
    --name "$${CONTAINER_NAME}" \
    --restart unless-stopped \
    -p "$${APP_PORT}:8080" \
    -e "PORT=8080" \
    -e "ENVIRONMENT=$${ENVIRONMENT}" \
    -e "APP_VERSION=$${IMAGE_TAG}" \
    -e "LOG_LEVEL=info" \
    --log-driver=awslogs \
    --log-opt "awslogs-region=$${AWS_REGION}" \
    --log-opt "awslogs-group=$${LOG_GROUP_NAME}" \
    --log-opt "awslogs-create-group=false" \
    "$${ECR_REPO_URL}:$${IMAGE_TAG}"
else
  echo "Image $${ECR_REPO_URL}:$${IMAGE_TAG} not yet in ECR; CI/CD will deploy on first push."
fi
