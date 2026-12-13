# =============================================================================
# Remote State Configuration (S3 + DynamoDB State Locking)
#
# Before running `terraform init`, create the S3 bucket and DynamoDB table once:
#   aws s3api create-bucket --bucket <your-tf-state-bucket> --region us-east-1
#   aws s3api put-bucket-versioning --bucket <your-tf-state-bucket> \
#     --versioning-configuration Status=Enabled
#   aws dynamodb create-table --table-name devops-task-tf-locks \
#     --attribute-definitions AttributeName=LockID,AttributeType=S \
#     --key-schema AttributeName=LockID,KeyType=HASH \
#     --billing-mode PAY_PER_REQUEST
#
# Then initialize with environment-specific state key:
#   terraform init -backend-config="bucket=<your-tf-state-bucket>" \
#     -backend-config="key=devops-task/staging/terraform.tfstate"
# =============================================================================
terraform {
  backend "s3" {
    bucket         = "REPLACE_WITH_YOUR_TF_STATE_BUCKET"
    key            = "devops-task/terraform.tfstate"
    region         = "us-east-1"
    dynamodb_table = "devops-task-tf-locks"
    encrypt        = true
  }
}
