# One image, three modes (web, hooks, worker): the Go binary with the React UI embedded.
#
#   docker build --build-arg VERSION=$(git describe --tags --always) -t ghcr.io/workflowproj/workflow:dev .
#
# Stages
#   web       Node 22: npm ci + npm run build -> /src/web/dist
#   ui-none   an empty UI (build with --build-arg UI_STAGE=ui-none when web/ is not needed;
#             the binary then serves a "UI not built" page)
#   go        Go toolchain with the module cache (shared by the two Go builds)
#   build     Go: copies the UI into internal/webui/dist and builds a static binary
#   fakejira  the fake Jira site the CI e2e job imports from (--target fakejira; never published)
#   runtime   distroless static, non-root (default target)
#
# The Node and Go stages run on the build platform and cross-compile, so multi-arch builds
# (linux/amd64 + linux/arm64) do not need QEMU for the expensive steps.
#
# Base images are pinned by tag and digest in the FROM lines, where Dependabot finds them and bumps
# tag and digest together each week (it can't see an image named through an ARG). It skips major
# versions (.github/dependabot.yml) and keeps the -alpine3.24 suffix, so a new Node major or Alpine
# release is a manual change. The Security workflow's govulncheck job reads the Go version from the
# golang FROM line.

# Which stage provides the UI assets: "web" (default) or "ui-none".
ARG UI_STAGE=web

# ---------------------------------------------------------------------------
FROM --platform=$BUILDPLATFORM node:22.23.5-alpine3.24@sha256:1314fb30ec37592d5845e5a160d522c0e680972aa534549940b8d73bde88481a AS web
ENV CI=true \
    NPM_CONFIG_UPDATE_NOTIFIER=false \
    NPM_CONFIG_FUND=false \
    NPM_CONFIG_AUDIT=false
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
# The OpenAPI spec sits next to web/ so scripts that reference ../api keep working.
COPY api/ /src/api/
COPY web/ ./
RUN npm run build

# ---------------------------------------------------------------------------
FROM scratch AS ui-none
COPY internal/webui/dist/.gitkeep /src/web/dist/.gitkeep

FROM ${UI_STAGE} AS ui

# ---------------------------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868 AS go
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

FROM go AS build
COPY api/ api/
COPY cmd/ cmd/
COPY internal/ internal/
# Same as `make embed-web`: replace the embed directory with the built UI.
RUN rm -rf internal/webui/dist && mkdir -p internal/webui/dist
COPY --from=ui /src/web/dist/ internal/webui/dist/
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    touch internal/webui/dist/.gitkeep && \
    GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -buildvcs=false \
      -ldflags "-s -w -X github.com/workflowproj/workflow/internal/telemetry.Version=${VERSION}" \
      -o /out/wfm ./cmd/wfm

# ---------------------------------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab AS distroless

# ---------------------------------------------------------------------------
# The fake Jira of internal/jiraimport/jiratest, for the CI e2e job's import test
# (deploy/k3d/fakejira). Needs neither the UI nor the app binary.
FROM go AS fakejira-build
COPY internal/ internal/
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -buildvcs=false -ldflags "-s -w" -o /out/fakejira ./internal/jiraimport/jiratest/fakejira

FROM distroless AS fakejira
COPY --from=fakejira-build /out/fakejira /fakejira
USER 65532:65532
EXPOSE 8599
ENTRYPOINT ["/fakejira"]

# ---------------------------------------------------------------------------
# Last, so it stays the default target.
FROM distroless AS runtime
ARG VERSION=dev
LABEL org.opencontainers.image.title="workflow" \
      org.opencontainers.image.description="Workflow platform: web, hooks and worker modes in one binary" \
      org.opencontainers.image.source="https://github.com/workflowproj/workflow" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.licenses="Apache-2.0"
COPY --from=build /out/wfm /wfm
# The Apache License requires the licence and NOTICE with every copy.
COPY LICENSE NOTICE /licenses/
# distroless "nonroot" (65532). Numeric so runAsNonRoot can verify it.
USER 65532:65532
# 8080: UI/API (web) or webhooks/SCIM (hooks). 9090: /metrics, /healthz, /readyz (every mode).
EXPOSE 8080 9090
ENTRYPOINT ["/wfm"]
CMD ["serve"]
