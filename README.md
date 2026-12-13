# DevOps Engineer Candidate Assessment Task

An end-to-end, production-grade implementation of a containerized Go microservice with automated CI/CD, Terraform AWS infrastructure, Kubernetes deployment manifests, a full 6-component observability stack, and Linux operational automation.

---

## Repository Structure

```text
.
├── app/                                # Go HTTP microservice & unit tests
│   ├── go.mod
│   ├── main.go                         # /, /health, /metrics, structured JSON logs, SIGTERM shutdown
│   └── main_test.go                    # Unit tests for all endpoints & error metrics
├── .github/workflows/
│   ├── pr-check.yml                    # PR gate: go vet, golangci-lint, tests, hadolint, shellcheck, Trivy
│   └── deploy.yml                      # Main CD: OIDC -> multi-arch ECR push -> SSM deploy + rollback
├── terraform/
│   ├── versions.tf                     # Terraform & AWS provider constraints
│   ├── backend.tf                      # S3 remote state + DynamoDB locking
│   ├── variables.tf                    # Environment-agnostic input variables
│   ├── main.tf                         # ECR, CloudWatch Logs, least-privilege IAM, SG, EC2
│   ├── outputs.tf                      # Instance ID, public IP, ECR URL, Log Group
│   ├── scripts/user_data.sh            # EC2 Docker bootstrap with CloudWatch Logs driver
│   └── environments/
│       ├── staging.tfvars              # Staging sizing & 7-day log retention
│       └── prod.tfvars                 # Production sizing & 30-day log retention
├── k8s/                                # Kubernetes manifests (Kustomize-ready)
│   ├── kustomization.yaml
│   ├── namespace.yaml                  # Restricted Pod Security Standard namespace
│   ├── configmap.yaml                  # Non-sensitive runtime configuration
│   ├── secret.example.yaml             # Template only (never commit real secrets)
│   ├── deployment.yaml                 # 2 replicas, RollingUpdate, probes, non-root, readOnlyRootFS
│   ├── service.yaml                    # ClusterIP Service
│   ├── ingress.yaml                    # NGINX Ingress (with port-forward alternative)
│   └── hpa.yaml                        # CPU-based HorizontalPodAutoscaler (2-5 replicas)
├── monitoring/
│   ├── alertmanager/
│   │   └── alertmanager.yml            # Routes firing alerts to Slack or Discord webhooks
│   ├── prometheus/
│   │   ├── prometheus.yml              # Scrape configs: app, node-exporter, cadvisor
│   │   └── alerts.yml                  # 5 alerting rules with justified thresholds & `for` durations
│   ├── loki/
│   │   └── loki-config.yml             # TSDB v13 schema + 168h (7-day) retention compactor
│   ├── alloy/
│   │   └── config.alloy                # Docker log discovery + JSON parsing (low-cardinality labels)
│   └── grafana/
│       ├── provisioning/               # Auto-provisioned datasources & dashboards
│       └── dashboards/
│           ├── application.json        # Request rate, error rate, p50/p95/p99 latency + Loki logs
│           ├── host.json               # Host CPU, memory, disk, network (Node Exporter)
│           └── containers.json         # Container CPU, memory, memory % vs limit (cAdvisor)
├── scripts/
│   ├── system_health.sh                # CPU/Mem/Disk/Load/Top-5 procs, --json, log rotation, exit codes
│   ├── cron.example                    # 5-minute cron schedule
│   └── systemd/
│       ├── system-health.service
│       └── system-health.timer         # 5-minute systemd timer
├── Dockerfile                          # Multi-stage build (golang:1.23.6-alpine -> distroless:nonroot)
├── .dockerignore
├── docker-compose.yml                  # Local app on :8080 with healthcheck & resource limits
├── docker-compose.monitoring.yml       # Full 6-component observability stack
├── .env.example                        # Template for local environment variables
└── README.md
```

---

## Architecture Diagram

```mermaid
flowchart LR
  subgraph Dev["Developer & CI/CD (GitHub Actions)"]
    Commit["Git Push / PR"] --> PR["PR Checks<br/>go vet, tests, hadolint,<br/>shellcheck, Trivy CRITICAL"]
    PR --> Main["Merge to main"]
    Main --> Buildx["Multi-Arch Build<br/>linux/amd64, linux/arm64"]
    Buildx -->|"GitHub OIDC (No static keys)"| ECR["Amazon ECR<br/>sha-xxxxxxx & v1.0.x"]
  end

  subgraph AWS["AWS Infrastructure (Terraform)"]
    ECR -->|"SSM RunCommand +<br/>/health smoke test<br/>(auto-rollback on fail)"| EC2["EC2 Instance<br/>Docker + awslogs"]
    EC2 --> CW["CloudWatch Logs<br/>(7d / 30d retention)"]
  end

  subgraph K8s["Local Kubernetes (kind / minikube)"]
    Ing["Ingress / port-forward"] --> Svc["Service :80"]
    Svc --> Pods["Deployment (2-5 pods via HPA)<br/>non-root + readOnlyRootFS"]
  end

  subgraph Obs["Local Observability Stack (Docker Internal Network)"]
    App["App :8080<br/>/metrics & JSON stdout"] -->|"scrape /metrics"| Prom["Prometheus<br/>(15d retention)"]
    NE["Node Exporter"] -->|"host metrics"| Prom
    CAdv["cAdvisor"] -->|"container metrics"| Prom
    App -->|"Docker socket logs"| Alloy["Grafana Alloy<br/>(JSON parse)"]
    Alloy -->|"level, path, env"| Loki["Loki<br/>(7d retention)"]
    Prom --> Graf["Grafana :3000<br/>(Only exposed port)"]
    Loki --> Graf
  end
```

---

## Prerequisites

- **Docker Engine** (`>= 24.0`) & **Docker Compose** (`v2+`)
- **Go** (`1.23+`) — for running unit tests locally
- **Terraform** (`>= 1.6.0`) & **AWS CLI v2** — for cloud provisioning
- **kubectl** + **kind** or **minikube** — for local Kubernetes deployment
- **hadolint** & **shellcheck** (optional locally; automated in CI)

---

## 1. Quick Start: Run App & Full Observability Stack Locally

1. **Create your local `.env` file** (Grafana credentials are required and never hardcoded):
   ```bash
   cp .env.example .env
   # Optionally edit .env to set a custom GF_SECURITY_ADMIN_PASSWORD
   ```

2. **Start the application and all 6 observability services**:
   ```bash
   docker compose -f docker-compose.yml -f docker-compose.monitoring.yml up -d --build
   ```

3. **Verify everything is healthy**:
   ```bash
   docker compose -f docker-compose.yml -f docker-compose.monitoring.yml ps
   curl -s http://localhost:8080/
   curl -s http://localhost:8080/health
   curl -s http://localhost:8080/metrics | head -n 20
   ```

4. **Access Grafana**:
   - Open **http://localhost:3000** in your browser.
   - Log in with the `GF_SECURITY_ADMIN_USER` and `GF_SECURITY_ADMIN_PASSWORD` from `.env` (default: `admin` / `changeme-local-only`).
   - Navigate to **Dashboards -> DevOps Assessment**:
     - **Application Metrics & Logs**: Request rate, error rate, p50/p95/p99 latency, and live Loki JSON logs side-by-side.
     - **Host Metrics (Node Exporter)**: CPU, memory, disk, and network I/O.
     - **Container Metrics (cAdvisor)**: Per-container CPU, memory working set, and memory % relative to limit.

5. **Generate sample traffic & simulated errors** (to see dashboards populate):
   ```bash
   for i in $(seq 1 20); do curl -s http://localhost:8080/ > /dev/null; done
   for i in $(seq 1 5); do curl -s http://localhost:8080/error-test > /dev/null; done
   ```

6. **Stop the stack**:
   ```bash
   docker compose -f docker-compose.yml -f docker-compose.monitoring.yml down
   ```

---

## 2. Running Unit Tests & Checking Docker Image Size

### Unit Tests
```bash
cd app
go vet ./...
go test -v -race -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

### Build & Inspect Final Image Size
```bash
docker build -t devops-task-api:1.0.0 .
docker images devops-task-api:1.0.0
```
Because the `Dockerfile` uses a multi-stage build compiling a static Go binary (`CGO_ENABLED=0 -ldflags="-s -w"`) into `gcr.io/distroless/static-debian12:nonroot`, the final image size is approximately **~10–14 MB** (compared to ~800+ MB for a full Go SDK image or ~20+ MB for Alpine).

---

## 3. CI/CD Pipeline (GitHub Actions)

Workflows live under `.github/workflows/`:

1. **`pr-check.yml`** (runs on every Pull Request to `main`):
   - **Code Quality & Tests**: `go vet`, `golangci-lint`, `go test -v -race -coverprofile=coverage.out`, and coverage summary posted to the PR job summary.
   - **IaC/Script Linting**: `hadolint` on `Dockerfile` and `shellcheck` on all `.sh` files.
   - **Security Gate**: Builds the container image and runs **Trivy** (`severity: CRITICAL`, `exit-code: "1"`). Any unfixed or OS/library `CRITICAL` vulnerability blocks the merge.

2. **`deploy.yml`** (runs on push to `main`):
   - Authenticates to AWS via **GitHub OIDC** (`id-token: write`, no long-lived AWS keys).
   - Builds a **multi-architecture** image (`linux/amd64`, `linux/arm64`) with GitHub Actions layer caching (`type=gha`).
   - Tags the image with both the immutable git commit SHA (`sha-<7chars>`) and a semantic version (`v1.0.<run_number>`).
   - Pushes to Amazon ECR and triggers an **AWS SSM** `RunCommand` on the EC2 instance that pulls the new image, runs a `/health` smoke test (5 retries), and **automatically rolls back** to the previous image tag if the smoke test fails.

### Required GitHub Configuration
| Type | Name | Example Value |
| :--- | :--- | :--- |
| **Secret** | `AWS_ROLE_ARN` | `arn:aws:iam::123456789012:role/github-actions-deploy` |
| **Variable** | `AWS_REGION` | `us-east-1` |
| **Variable** | `ECR_REPOSITORY` | `devops-task-staging-api` |
| **Variable** | `EC2_INSTANCE_ID` | `i-0abcd1234ef567890` |

---

## 4. Infrastructure as Code (Terraform)

All AWS infrastructure is defined in `terraform/`:

1. **Bootstrap Remote State** (one-time setup):
   ```bash
   aws s3api create-bucket --bucket my-devops-tf-state-bucket --region us-east-1
   aws s3api put-bucket-versioning --bucket my-devops-tf-state-bucket --versioning-configuration Status=Enabled
   aws dynamodb create-table \
     --table-name devops-task-tf-locks \
     --attribute-definitions AttributeName=LockID,AttributeType=S \
     --key-schema AttributeName=LockID,KeyType=HASH \
     --billing-mode PAY_PER_REQUEST
   ```

2. **Initialize, Plan, and Apply**:
   ```bash
   cd terraform
   terraform init \
     -backend-config="bucket=my-devops-tf-state-bucket" \
     -backend-config="key=devops-task/staging/terraform.tfstate"

   terraform plan -var-file=environments/staging.tfvars
   terraform apply -var-file=environments/staging.tfvars
   ```
   To provision production instead, switch `-var-file=environments/prod.tfvars` and use a separate state key (`devops-task/prod/terraform.tfstate`).

3. **Clean Up**:
   ```bash
   terraform destroy -var-file=environments/staging.tfvars
   ```

---

## 5. Kubernetes Deployment

Manifests are in `k8s/` and use Kustomize.

### Deploy to a Local Cluster (`kind` or `minikube`)
```bash
# 1. Build and load the local image into kind (or `eval $(minikube docker-env)` for minikube)
docker build -t devops-task-api:1.0.0 .
kind load docker-image devops-task-api:1.0.0

# 2. Apply namespace first, then create the Secret imperatively (never commit real secrets)
kubectl apply -f k8s/namespace.yaml
kubectl create secret generic devops-task-secret \
  --namespace devops-task \
  --from-literal=API_KEY="local-dev-key" \
  --dry-run=client -o yaml | kubectl apply -f -

# 3. Apply all manifests
kubectl apply -k k8s/

# 4. Verify pods, HPA, and service
kubectl get all -n devops-task
```

### Accessing the Service Locally
If your local cluster does not have an NGINX Ingress controller installed, use `port-forward`:
```bash
kubectl port-forward -n devops-task svc/devops-task-api 8080:80
curl http://localhost:8080/
```

### Zero-Downtime Rolling Update & Rollback Demo
Because `deployment.yaml` sets `maxUnavailable: 0` and `maxSurge: 1`, Kubernetes spins up a new pod and waits for `/health` readiness before terminating an old pod:

```bash
# 1. Build v1.0.1 and load into kind
docker build --build-arg APP_VERSION=1.0.1 -t devops-task-api:1.0.1 .
kind load docker-image devops-task-api:1.0.1

# 2. Trigger rolling update
kubectl set image deployment/devops-task-api api=devops-task-api:1.0.1 -n devops-task
kubectl rollout status deployment/devops-task-api -n devops-task
# Output:
# Waiting for deployment "devops-task-api" rollout to finish: 1 out of 2 new replicas have been updated...
# Waiting for deployment "devops-task-api" rollout to finish: 1 old replicas are pending termination...
# deployment "devops-task-api" successfully rolled out

# 3. Verify new version
curl -s http://localhost:8080/
# {"message":"Hello from DevOps Task!","status":"running","version":"1.0.1"}

# 4. Roll back to previous revision
kubectl rollout undo deployment/devops-task-api -n devops-task
kubectl rollout status deployment/devops-task-api -n devops-task
# Output:
# deployment "devops-task-api" successfully rolled out
```

### How This Setup Changes for Production on Amazon EKS
- **Ingress Controller**: Replace local NGINX Ingress with the **AWS Load Balancer Controller** provisioning an ALB with ACM TLS certificates (`alb.ingress.kubernetes.io/scheme: internet-facing`).
- **Secrets Management**: Replace imperative `kubectl create secret` with **External Secrets Operator (ESO)** syncing secrets from **AWS Secrets Manager** (or AWS KMS-encrypted Sealed Secrets).
- **Node Autoscaling**: Pair the pod-level HPA with **Karpenter** or **Cluster Autoscaler** so EC2 worker nodes scale out automatically when pods are `Pending`.
- **IAM Roles for Service Accounts (IRSA / EKS Pod Identity)**: Attach least-privilege IAM roles directly to Kubernetes `ServiceAccount`s so pods never inherit node-level EC2 IAM permissions.

---

## 6. Observability Stack Details

### Host Mounts & Privileges (Why They Are Needed)
- **Node Exporter** mounts `/proc:/host/proc:ro`, `/sys:/host/sys:ro`, and `/:/rootfs:ro` (all read-only) to read host kernel CPU, memory, network, and filesystem statistics.
- **cAdvisor** mounts `/`, `/var/run`, `/sys`, `/var/lib/docker`, and `/dev/disk` (read-only), plus `/dev/kmsg` and `privileged: true` so it can read Linux cgroup v1/v2 counters and per-container disk/memory limits from the Docker runtime.
- **Grafana Alloy** mounts `/var/run/docker.sock:ro` solely for Docker container discovery and reading container stdout/stderr logs.
- **Network Isolation**: None of Prometheus, Loki, Alloy, Node Exporter, or cAdvisor expose ports to the host; only Grafana (`3000`) is published.

### Alerting Rules & `for` Duration Reasoning (`monitoring/prometheus/alerts.yml`)
| Alert | Condition | `for` | Reasoning |
| :--- | :--- | :--- | :--- |
| `AppInstanceDown` | `up == 0` | `1m` | 4 failed 15s scrapes confirms a real outage rather than a brief container restart. |
| `HighErrorRate` | 4xx+5xx > 5% | `2m` | Filters out single-user typos/404s while catching sustained regressions quickly. |
| `HostDiskUsageHigh` | Disk > 80% | `5m` | Gives operations time to clean up before 100% disk full; ignores transient build spikes. |
| `ContainerMemoryNearLimit` | Mem > 85% | `3m` | Catches memory leaks early before the Linux OOM killer terminates the container. |
| `HighRequestLatencyP95` | p95 > 0.5s | `2m` | Alerts on sustained user-facing slowness without firing on a single GC pause. |

- **Alertmanager Routing (`monitoring/alertmanager/alertmanager.yml`)**: Prometheus forwards firing alerts to **Alertmanager** (`prom/alertmanager:v0.28.1` on the internal network), which groups alerts by severity and routes them to Slack or Discord webhooks (configure your webhook URL locally without committing it).

### Log Label Cardinality (`monitoring/alloy/config.alloy`)
Alloy parses JSON logs from `devops-task-app` and promotes only **bounded, low-cardinality** fields (`container`, `level`, `path`, `env`) as Loki stream labels. High-cardinality fields like `remote_addr`, `duration_ms`, and timestamps remain inside the JSON log body and are queried via `| json` in LogQL. This prevents Loki index explosion.

### Incident Walkthrough: *"An error spike appears on the Application dashboard. How do you find the cause using these tools?"*
1. **Spot the spike**: On the **Application Metrics & Logs** Grafana dashboard, the *HTTP Error Rate (%)* panel spikes above 5% (and *Request Latency* may also shift).
2. **Correlate in the same view**: Look directly at the **Application Logs (Loki - Live Stream)** panel next to it and filter by `{container="devops-task-app", level="error"}` (or `level="warn"` for 4xx).
3. **Identify the failing path & error**: Inspect the parsed JSON fields (`path`, `status`, `msg`, `duration_ms`) to see whether errors are concentrated on a specific route (e.g., `/error-test` returning `500`) or caused by a recent deployment (`version` field in every log line).
4. **Check infrastructure saturation**: Switch to the **Container Metrics (cAdvisor)** and **Host Metrics (Node Exporter)** dashboards to rule out CPU throttling, memory approaching its 128 MiB limit, or host disk exhaustion.

---

## 7. Linux Automation Script (`scripts/system_health.sh`)

```bash
# Show help
./scripts/system_health.sh --help

# Run with custom thresholds (exits 0=healthy, 1=warning, 2=critical)
./scripts/system_health.sh --cpu 90 --mem 85 --disk 80

# Output and log in JSON format
./scripts/system_health.sh --json --log-file health_log.txt
```

### Scheduling Every 5 Minutes
- **Systemd Timer**: Copy `scripts/systemd/system-health.service` and `scripts/systemd/system-health.timer` to `/etc/systemd/system/`, then run:
  ```bash
  sudo systemctl daemon-reload
  sudo systemctl enable --now system-health.timer
  ```
- **Cron**: See `scripts/cron.example` for a ready-to-use `*/5 * * * *` crontab entry.

---

## 8. Design Decisions

- **Distroless vs. Alpine**: Chose `gcr.io/distroless/static-debian12:nonroot` for the final runtime stage because Go compiles to a static binary. Removing the shell and package manager eliminates an entire class of CVEs and shrinks the image to ~12 MB. A built-in `-healthcheck` flag in `main.go` replaces `curl`/`wget` for Docker `HEALTHCHECK`.
- **EC2 vs. ECS vs. EKS**: Used a single EC2 instance in Terraform to stay within AWS Free Tier (`t3.micro`) and keep infrastructure transparent, while demonstrating Kubernetes orchestration separately in `k8s/`. For multi-service production workloads, ECS Fargate or EKS is preferred.
- **Tagging & Secrets Strategy**: Images are tagged with immutable git commit SHAs (`sha-<short>`) and semantic versions (`v1.0.<run>`), never relying on `latest`. CI/CD uses GitHub OIDC (`aws-actions/configure-aws-credentials`) so zero static AWS keys exist in GitHub Secrets.
- **Log Label Choices**: Only `container`, `level`, `path` (normalized so unknown paths map to `/other`), and `env` become Loki labels; dynamic fields stay in the JSON payload.

---

## 9. Deployment & Rollback Strategy

1. **Pull Request**: `pr-check.yml` enforces linting, unit tests, and Trivy `CRITICAL` vulnerability scanning before code can merge to `main`.
2. **Release to EC2**: `deploy.yml` builds and pushes immutable tags to ECR, then deploys via AWS SSM. It runs a `/health` smoke test; if unhealthy, it automatically restarts the previous container image tag.
3. **Kubernetes**: `RollingUpdate` (`maxSurge: 1`, `maxUnavailable: 0`) ensures zero downtime, and `kubectl rollout undo` provides instant one-command rollback.

---

## 10. Security Considerations

- **Secrets Management**: `.env`, `*.tfstate`, and keys are gitignored. Local Grafana credentials use `.env` (from `.env.example`). Kubernetes secrets use a non-committed template (`secret.example.yaml`). AWS auth uses IAM Instance Profiles and GitHub OIDC.
- **Image Scanning**: Trivy blocks `CRITICAL` vulnerabilities on every PR; ECR `scan_on_push` provides registry-level scanning.
- **IAM & Host Hardening**: EC2 Security Group exposes only port `8080` (SSH port 22 is closed; access is via SSM). IMDSv2 is enforced (`http_tokens = "required"`), EBS volumes are encrypted, and containers run as non-root with `read_only` root filesystems and `cap_drop: [ALL]`.

---

## 11. Rough Monthly AWS Cost Estimate (Production)

| Resource | Configuration | Est. Monthly Cost (USD) |
| :--- | :--- | :--- |
| **EC2 Instance** | 1x `t3.small` (2 vCPU, 2 GB RAM, on-demand `us-east-1`) | ~$15.18 |
| **EBS Storage** | 20 GB `gp3` encrypted | ~$1.60 |
| **Amazon ECR** | ~1 GB stored images + minimal pull transfer | ~$0.10 |
| **CloudWatch Logs** | ~2 GB/month ingestion + 30-day retention | ~$1.10 |
| **S3 + DynamoDB (TF State)** | < 10 MB state + pay-per-request locks | < $0.10 |
| **Total Estimate** | | **~$18 / month** *(or ~$0–$2/mo on Free Tier `t3.micro`)* |

---

## 12. What I Would Improve With More Time

- Add **OpenTelemetry** distributed tracing exported to **Grafana Tempo**.
- Package the `k8s/` manifests as a **Helm chart** with `values-staging.yaml` and `values-prod.yaml`.
- Add **Cosign** image signing and **SBOM** generation in `deploy.yml`.
