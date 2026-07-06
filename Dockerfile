# Multi-stage build: compile a static binary, then ship it on a minimal image.
FROM golang:1.22-alpine AS build

WORKDIR /src

# Cache module downloads separately from the source for faster rebuilds.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# CGO disabled → a fully static binary that runs on scratch/alpine unchanged.
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w -X main.version=$(cat VERSION 2>/dev/null || echo docker)" \
    -o /out/driftwatch ./cmd/driftwatch

# ---

FROM alpine:3.20

# ca-certificates for HTTPS calls to the GitHub/GitLab APIs; git for go-git's
# on-disk operations when reconciling a mounted working tree.
RUN apk add --no-cache ca-certificates git && \
    adduser -D -u 10001 driftwatch

WORKDIR /work
COPY --from=build /out/driftwatch /usr/local/bin/driftwatch
COPY --from=build /src/examples /work/examples
COPY --from=build /src/driftwatch.yaml /work/driftwatch.yaml

USER driftwatch

# Default to the CI-safe one-shot check; override with `run` for the scheduler.
ENTRYPOINT ["driftwatch"]
CMD ["check"]
