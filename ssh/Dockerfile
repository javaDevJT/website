# syntax=docker/dockerfile:1
FROM golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS builder
ARG QB_SOURCE_COMMIT
# The native snapshotter copies the parent filesystem for every build step.
# Mount the source read-only and keep Go's temporary caches out of snapshots.
RUN --mount=type=bind,target=/src \
    cd /src && test "${#QB_SOURCE_COMMIT}" = 40 && printf '%s' "$QB_SOURCE_COMMIT" | grep -Eq '^[a-f0-9]{40}$' \
    && command -v ssh && go mod download && go mod verify \
    && go vet ./... && go test -race -count=1 ./... \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.sourceCommit=$QB_SOURCE_COMMIT" -o /out/portfolio . \
    && go clean -cache -modcache

FROM scratch AS runtime
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder --chmod=0555 /out/portfolio /portfolio
USER 65532:65532
ENTRYPOINT ["/portfolio"]
