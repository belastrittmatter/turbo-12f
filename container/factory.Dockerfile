FROM oven/bun:1.4.5 AS ui-builder
WORKDIR /src/factory/internal/ui/web
COPY factory/internal/ui/web/package.json factory/internal/ui/web/bun.lock ./
RUN bun install --frozen-lockfile
COPY factory/internal/ui/web/ ./
RUN bun run build

FROM golang:1.27-bookworm AS go-src
WORKDIR /src/factory
COPY factory/ ./
COPY --from=ui-builder /src/factory/internal/ui/web/dist ./internal/ui/web/dist
RUN touch ./internal/ui/web/dist/.gitkeep

FROM node:26.13.1-bookworm-slim AS node-runtime

FROM golang:1.27-bookworm AS go-test-base
RUN apt-get update && apt-get install -y --no-install-recommends jq \
 && rm -rf /var/lib/apt/lists/*
COPY --from=oven/bun:1.4.5 /usr/local/bin/bun /usr/local/bin/bun
COPY --from=node-runtime /usr/local/bin/node /usr/local/bin/node
COPY --from=node-runtime /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/npm
RUN ln -sf /usr/local/lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm

FROM go-test-base AS go-test
WORKDIR /src/factory
COPY --from=go-src /src/factory ./
RUN pkgs="$(go list ./cmd/... ./tests/unit/... | grep -vE '/tests/unit/(devops|system)$')" \
 && go test -short $pkgs

FROM go-src AS go-builder
ARG BUILD_COMMIT=""
ARG BUILD_TIME=""
RUN go build -ldflags "-X main.buildCommit=${BUILD_COMMIT} -X main.buildTime=${BUILD_TIME}" -o /out/ ./cmd/...

FROM oven/bun:1.4.5 AS docs-builder
WORKDIR /src/factory/docs-site
COPY factory/docs-site/package.json factory/docs-site/bun.lock ./
RUN bun install --frozen-lockfile
COPY factory/docs-site/ ./
RUN bun run build

FROM nginx:1.27-alpine AS docs
ENV T12_DOCS_CHAT_UPSTREAM=127.0.0.1:8790
COPY factory/container/docs-nginx.conf /etc/nginx/templates/default.conf.template
COPY --from=docs-builder /src/factory/docs-site/out /usr/share/nginx/html
EXPOSE 8791

FROM docker:29-cli AS docker-cli

FROM debian:bookworm-slim AS factory
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends \
    bash ca-certificates curl git libatomic1 openssh-client procps tzdata \
 && rm -rf /var/lib/apt/lists/*
COPY --from=docker-cli /usr/local/bin/docker /usr/local/bin/docker
ENV MISE_DATA_DIR=/opt/mise \
    MISE_CACHE_DIR=/tmp/mise-cache \
    PATH="/opt/mise/shims:/usr/local/bin:/usr/bin:/bin"
RUN arch="${TARGETARCH:-$(dpkg --print-architecture)}" \
 && case "$arch" in \
      amd64) MISE_ARCH=x64; MISE_SHA=8366f07309794f93cfdd7343e3de3d5294c185165a0ec418426508cf0733e3d7 ;; \
      arm64) MISE_ARCH=arm64; MISE_SHA=638faf3b6eb49228557876ebf3826b08011f8359599df377406b3d648a5a1d9b ;; \
      *) echo "unsupported arch: $arch" >&2; exit 1 ;; \
    esac \
 && curl -fsSL "https://github.com/jdx/mise/releases/download/v2026.11.11/mise-v2026.11.11-linux-${MISE_ARCH}.tar.gz" -o /tmp/mise.tgz \
 && echo "${MISE_SHA}  /tmp/mise.tgz" | sha256sum -c - \
 && tar -xzf /tmp/mise.tgz -C /tmp \
 && install -m 0755 /tmp/mise/bin/mise /usr/local/bin/mise \
 && rm -rf /tmp/mise /tmp/mise.tgz
WORKDIR /etc/t12
COPY mise.toml /etc/t12/mise.toml
RUN mise trust /etc/t12/mise.toml \
 && mise install \
 && rm -rf /tmp/mise-cache \
 && for s in /opt/mise/shims/*; do ln -sf "$s" "/usr/local/bin/$(basename "$s")"; done \
 && printf 'export PATH="/opt/mise/shims:$PATH"\nexport MISE_GLOBAL_CONFIG_FILE=/etc/t12/mise.toml\n' > /etc/profile.d/t12-mise.sh
ENV MISE_GLOBAL_CONFIG_FILE=/etc/t12/mise.toml \
    T12_ROOT=/var/lib/t12 \
    T12_ADMIN_SOCKET=/run/t12/admin.sock \
    T12_SANDBOX_ADAPTER=docker \
    T12_CONTAINER_USER=0:0 \
    T12_DOCS_DIR=/usr/share/t12/docs
COPY --from=docs-builder /src/factory/docs-site/out/llms-full.txt /usr/share/t12/docs/llms-full.txt
COPY --from=docs-builder /src/factory/docs-site/out/llms.txt /usr/share/t12/docs/llms.txt
COPY --from=go-builder /out/ /usr/local/bin/
COPY factory/container/entrypoint.sh /usr/local/bin/t12-entrypoint.sh
RUN chmod +x /usr/local/bin/t12-entrypoint.sh
WORKDIR /var/lib/t12
ENTRYPOINT ["/usr/local/bin/t12-entrypoint.sh"]
