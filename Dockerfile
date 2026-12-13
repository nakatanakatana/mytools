ARG BUILDER=builder
FROM golang:1.27@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS builder

WORKDIR /app/source

# renovate: datasource=go depName=go.opentelemetry.io/otelc
ARG OTELC_VERSION=v1.3.0
RUN go install go.opentelemetry.io/otelc/tool/cmd/otelc@${OTELC_VERSION}

COPY go.* ./
RUN mkdir /app/output
RUN go mod download

COPY ./ /app/source

ARG CGO_ENABLED=0

RUN go build -o /app/output ./cmd/...
RUN otelc go build -o /app/output/ ./cmd/nostr-relay ./cmd/nostr-bridge

FROM ${BUILDER} AS builder-from

FROM gcr.io/distroless/static@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a AS base
COPY --from=builder-from /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/

# sarif-to-codequality image
FROM base AS sarif-to-codequality
COPY --from=builder-from /app/output/sarif-to-codequality /app/
ENTRYPOINT ["/app/sarif-to-codequality"]

# nip05 image
FROM base AS nip05
COPY --from=builder-from /app/output/nip05 /app/
ENTRYPOINT ["/app/nip05"]

# wsl-keyring image
FROM base AS wsl-keyring
COPY --from=builder-from /app/output/wsl-keyring /app/
ENTRYPOINT ["/app/wsl-keyring"]

# ff image
FROM base AS ff
COPY --from=builder-from /app/output/ff /app/
ENTRYPOINT ["/app/ff"]

# nostr-relay image
FROM base AS nostr-relay
COPY --from=builder-from /app/output/nostr-relay /app/
ENV OTEL_SERVICE_NAME=nostr-relay
ENTRYPOINT ["/app/nostr-relay"]

# nostr-bridge image
FROM base AS nostr-bridge
COPY --from=builder-from /app/output/nostr-bridge /app/
ENV OTEL_SERVICE_NAME=nostr-bridge
ENTRYPOINT ["/app/nostr-bridge"]

# litestream-controller image
FROM base AS litestream-controller
COPY --from=builder-from /app/output/litestream-controller /app/
ENTRYPOINT ["/app/litestream-controller"]

# sandbox-control image
FROM base AS sandbox-control
COPY --from=builder-from /app/output/sandbox-control /app/
USER 1000:1000
ENTRYPOINT ["/app/sandbox-control"]

# credential-broker image
FROM base AS credential-broker
COPY --from=builder-from /app/output/credential-broker /app/
USER 1000:1000
ENTRYPOINT ["/app/credential-broker"]

# all apps image
FROM base AS mytools
COPY --from=builder-from /app/output /app
