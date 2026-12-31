ARG BUILDER=builder
FROM docker.io/library/node:26-bookworm-slim@sha256:91800df00693b328158b9ed5ed77eb28d63afdba500fed37789eed57dc17e214 AS nostr-client-frontend
WORKDIR /app/frontend
COPY internal/nostrclient/web/frontend/package.json internal/nostrclient/web/frontend/package-lock.json ./
RUN npm ci
COPY internal/nostrclient/web/frontend/ ./
RUN npm run build

FROM docker.io/library/node:26-bookworm-slim@sha256:91800df00693b328158b9ed5ed77eb28d63afdba500fed37789eed57dc17e214 AS sandbox-control-frontend
WORKDIR /app/frontend
COPY internal/sandboxcontrol/web/frontend/package.json internal/sandboxcontrol/web/frontend/package-lock.json ./
RUN npm ci
COPY internal/sandboxcontrol/web/frontend/ ./
RUN npm run build

FROM golang:1.27@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS builder

WORKDIR /app/source

# renovate: datasource=go depName=go.opentelemetry.io/otelc
ARG OTELC_VERSION=v1.3.0
RUN go install go.opentelemetry.io/otelc/tool/cmd/otelc@${OTELC_VERSION}

# renovate: datasource=github-releases depName=obra/superpowers
ARG SUPERPOWERS_VERSION=v7.1.0
RUN mkdir -p /opt/superpowers \
    && curl -fsSL "https://github.com/obra/superpowers/archive/refs/tags/${SUPERPOWERS_VERSION}.tar.gz" \
    | tar -xz --strip-components=1 -C /opt/superpowers "superpowers-${SUPERPOWERS_VERSION#v}/skills"

COPY go.* ./
RUN mkdir /app/output
RUN go mod download

COPY ./ /app/source
RUN rm -rf /app/source/internal/nostrclient/web/dist/assets /app/source/internal/sandboxcontrol/web/dist/assets
COPY --from=nostr-client-frontend /app/dist /app/source/internal/nostrclient/web/dist
COPY --from=sandbox-control-frontend /app/dist /app/source/internal/sandboxcontrol/web/dist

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

# k8s-ops-mcp image
FROM base AS k8s-ops-mcp
COPY --from=builder-from /app/output/k8s-ops-mcp /app/
USER 65532:65532
ENTRYPOINT ["/app/k8s-ops-mcp"]

# nostr-client image
FROM base AS nostr-client
COPY --from=builder-from /app/output/nostr-client /app/
USER 1000:1000
ENTRYPOINT ["/app/nostr-client"]

# pi-sandbox image (Node.js + pi-coding-agent + pty-supervisor + bundled xterm.js)
FROM docker.io/library/node:26-bookworm-slim@sha256:91800df00693b328158b9ed5ed77eb28d63afdba500fed37789eed57dc17e214 AS pi-sandbox
# renovate: datasource=npm depName=@earendil-works/pi-coding-agent
ARG PI_VERSION=1.12.0
# renovate: datasource=npm depName=@xterm/xterm
ARG XTERM_VERSION=6.0.0
# renovate: datasource=npm depName=@xterm/addon-fit
ARG XTERM_FIT_VERSION=0.11.0
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    fd-find \
    git \
    jq \
    openssh-client \
    ripgrep \
    && ln -s /usr/bin/fdfind /usr/local/bin/fd \
    && rm -rf /var/lib/apt/lists/* \
    && npm install -g --ignore-scripts @earendil-works/pi-coding-agent@${PI_VERSION} \
    && mkdir -p /opt/pty-supervisor/static /tmp/xterm-bundle \
    && npm --prefix /tmp/xterm-bundle install --no-save --ignore-scripts @xterm/xterm@${XTERM_VERSION} @xterm/addon-fit@${XTERM_FIT_VERSION} \
    && cp /tmp/xterm-bundle/node_modules/@xterm/xterm/lib/xterm.js /opt/pty-supervisor/static/xterm.js \
    && cp /tmp/xterm-bundle/node_modules/@xterm/xterm/css/xterm.css /opt/pty-supervisor/static/xterm.css \
    && cp /tmp/xterm-bundle/node_modules/@xterm/addon-fit/lib/addon-fit.js /opt/pty-supervisor/static/addon-fit.js \
    && rm -rf /tmp/xterm-bundle /root/.npm \
    && usermod -l pi -d /home/pi -m node \
    && groupmod -n pi node \
    && mkdir -p /workspace /home/pi/.pi/agent /home/pi/.local/state/pty-supervisor \
    && chown -R 1000:1000 /workspace /home/pi
COPY --from=builder-from /app/output/pty-supervisor /usr/local/bin/pty-supervisor
COPY --from=builder-from /opt/superpowers/skills /opt/superpowers/skills
USER 1000:1000
WORKDIR /workspace
ENV HOME=/home/pi
ENTRYPOINT ["/usr/local/bin/pty-supervisor"]
CMD ["--", "pi"]

# pi-durable-runner image (Node.js + @earendil-works/pi-durable + SQLite WAL)
FROM docker.io/library/node:26-bookworm-slim@sha256:91800df00693b328158b9ed5ed77eb28d63afdba500fed37789eed57dc17e214 AS pi-durable-runner-build
WORKDIR /app
COPY cmd/pi-durable-runner/package.json cmd/pi-durable-runner/package-lock.json ./
RUN npm ci --ignore-scripts
COPY cmd/pi-durable-runner/tsconfig.json ./
COPY cmd/pi-durable-runner/src ./src
RUN npm run build && npm prune --omit=dev --ignore-scripts

FROM docker.io/library/node:26-bookworm-slim@sha256:91800df00693b328158b9ed5ed77eb28d63afdba500fed37789eed57dc17e214 AS pi-durable-runner
WORKDIR /app
COPY --from=pi-durable-runner-build /app/package.json ./
COPY --from=pi-durable-runner-build /app/node_modules ./node_modules
COPY --from=pi-durable-runner-build /app/dist ./dist
COPY --from=builder-from /opt/superpowers/skills /opt/superpowers/skills
RUN mkdir -p /var/lib/pi-durable && chown -R 1000:1000 /app /var/lib/pi-durable
USER 1000:1000
ENV NODE_ENV=production
ENV SKILLS_DIRS=/opt/superpowers/skills
ENTRYPOINT ["node", "/app/dist/index.js"]

# all apps image
FROM base AS mytools
COPY --from=builder-from /app/output /app
