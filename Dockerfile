# =============================================================================
# Stage 1: Builder
# Pinned Go Alpine image for reproducible, minimal static binary compilation.
# =============================================================================
FROM golang:1.23.6-alpine3.21 AS builder

# Build arguments for injecting version and OCI metadata at build time
ARG APP_VERSION=1.0.0
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src

# Copy module definition first to leverage Docker layer caching
COPY app/go.mod ./
RUN go mod download

# Copy application source code
COPY app/ ./

# Compile a statically linked binary with CGO disabled and debug symbols stripped
# -ldflags="-s -w" reduces binary size; -X injects the build-time version
RUN CGO_ENABLED=0 go build \
    -trimpath \
    -ldflags="-s -w -X main.appVersion=${APP_VERSION}" \
    -o /out/server \
    .

# =============================================================================
# Stage 2: Minimal Runtime Image (Distroless)
# Uses Google's distroless static image with built-in nonroot user (UID 65532).
# No shell, package manager, or unnecessary binaries -> minimal attack surface.
# =============================================================================
FROM gcr.io/distroless/static-debian12:nonroot

ARG APP_VERSION=1.0.0
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

# Standard OCI Image Labels
LABEL org.opencontainers.image.title="devops-task-api" \
      org.opencontainers.image.description="Production-grade Go microservice for DevOps assessment" \
      org.opencontainers.image.version="${APP_VERSION}" \
      org.opencontainers.image.revision="${GIT_COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.licenses="MIT"

WORKDIR /app

# Copy only the compiled binary from the builder stage
COPY --from=builder /out/server /app/server

# Run explicitly as non-root user (UID 65532)
USER nonroot:nonroot

# Document exposed port (configured via PORT env var, default 8080)
EXPOSE 8080

# Built-in healthcheck flag avoids needing curl/wget inside distroless
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD ["/app/server", "-healthcheck"]

ENTRYPOINT ["/app/server"]
