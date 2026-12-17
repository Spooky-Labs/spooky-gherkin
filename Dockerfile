# syntax=docker/dockerfile:1

# ---------------------------------------------------------------------------
# Build
# ---------------------------------------------------------------------------
# The Go go.mod names.
FROM golang:1.27.5-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build

WORKDIR /src

# The module graph first, so `go mod download` is cached apart from the source.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .

ARG VERSION=dev
ARG TARGETOS=linux
ARG TARGETARCH=amd64

# Static (CGO off) for the distroless base; -trimpath and -buildvcs=false make
# the same source produce the same bytes. The build info still records the
# Gherkin module's version, which the server reports.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build \
      -trimpath \
      -buildvcs=false \
      -ldflags="-s -w -X github.com/spooky-labs/spooky-gherkin/server.version=${VERSION}" \
      -o /out/spooky-gherkin \
      ./cmd/spooky-gherkin

# ---------------------------------------------------------------------------
# Run
# ---------------------------------------------------------------------------
# distroless static: no shell, no package manager, no libc, and the nonroot
# user. The server makes no outbound calls.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

# distroless's nonroot user, numerically: Kubernetes' runAsNonRoot check cannot
# resolve a name.
USER 65532:65532

COPY --from=build --chown=65532:65532 /out/spooky-gherkin /spooky-gherkin

EXPOSE 8080

# With no arguments the server speaks stdio; the Deployment passes -http.
ENTRYPOINT ["/spooky-gherkin"]
