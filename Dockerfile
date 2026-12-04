# Stage 1 ("build"): has the full Go toolchain and compiles both binaries.
# The version matches the "go" line in go.mod.
FROM golang:1.27.4-trixie AS build

WORKDIR /src

# Copy only the module files first and download dependencies.
# Docker caches this layer, so it is reused until go.mod or go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ cmd/
COPY internal/ internal/

# CGO_ENABLED=0 builds static binaries that need no C library,
# so they can run on the distroless "static" image below.
RUN CGO_ENABLED=0 go build -o /out/orders-api ./cmd/orders-api \
 && CGO_ENABLED=0 go build -o /out/orders-worker ./cmd/orders-worker

# The two final stages below share the build stage. compose.yaml picks one
# with build.target, so each image holds only its own binary.
# distroless has no version tags, so the image is pinned by digest.
# Digest from: docker buildx imagetools inspect gcr.io/distroless/static-debian13:nonroot

# Stage "worker": orders-worker.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS worker
COPY --from=build /out/orders-worker /orders-worker
USER 65532:65532
# Health server for /healthz and /readyz (WORKER_HTTP_ADDR).
EXPOSE 8081
ENTRYPOINT ["/orders-worker"]

# Stage "api": orders-api. It is the last stage, so a plain
# "docker build ." without --target still builds the API as before.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS api

COPY --from=build /out/orders-api /orders-api

# The nonroot image already uses this user; writing it here makes it explicit.
# 65532 is the value of .Config.User measured with docker image inspect.
USER 65532:65532

EXPOSE 8080

# Exec form (a JSON list) is required: the image has no shell to run a string.
# It also makes orders-api PID 1, so it receives SIGTERM from docker stop directly.
ENTRYPOINT ["/orders-api"]
