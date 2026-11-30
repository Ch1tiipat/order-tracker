# Stage 1 ("build"): has the full Go toolchain and compiles the binary.
# The version matches the "go" line in go.mod.
FROM golang:1.27.4-trixie AS build

WORKDIR /src

# Copy only the module files first and download dependencies.
# Docker caches this layer, so it is reused until go.mod or go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ cmd/
COPY internal/ internal/

# CGO_ENABLED=0 builds a static binary that needs no C library,
# so it can run on the distroless "static" image below.
RUN CGO_ENABLED=0 go build -o /out/orders-api ./cmd/orders-api

# Stage 2 (run): only the binary. No shell, no package manager, no Go toolchain.
# distroless has no version tags, so the image is pinned by digest.
# Digest from: docker buildx imagetools inspect gcr.io/distroless/static-debian13:nonroot
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

COPY --from=build /out/orders-api /orders-api

# The nonroot image already uses this user; writing it here makes it explicit.
# 65532 is the value of .Config.User measured with docker image inspect.
USER 65532:65532

EXPOSE 8080

# Exec form (a JSON list) is required: the image has no shell to run a string.
# It also makes orders-api PID 1, so it receives SIGTERM from docker stop directly.
ENTRYPOINT ["/orders-api"]
