# syntax=docker/dockerfile:1.7
# Multi-stage build for the Servera control plane and node agent.
#   docker build -f deploy/docker/Dockerfile --target server -t servera/server .
#   docker build -f deploy/docker/Dockerfile --target agent  -t servera/agent  .

FROM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=web /web/dist ./web/dist
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/servera-server ./cmd/servera-server && \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/servera-agent ./cmd/servera-agent

FROM alpine:3.23 AS server
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H -u 10001 servera && \
    install -d -o servera -g servera -m 0700 /var/lib/servera-server
COPY --from=build /out/servera-server /usr/local/bin/servera-server
# CLI uploads (`servera up`) are kept here until the build has fetched them.
VOLUME /var/lib/servera-server
USER servera
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=30s CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/servera-server"]

# The agent talks to the Docker socket and runs git for checkouts, so it runs as root
# inside its container; it is the only Servera component with host-level access.
FROM alpine:3.23 AS agent
# wireguard-tools, iproute2 and iptables are used by the mesh helper (same image).
RUN apk add --no-cache ca-certificates tzdata git openssh-client wireguard-tools iproute2 iptables ip6tables
COPY --from=build /out/servera-agent /usr/local/bin/servera-agent
ENTRYPOINT ["/usr/local/bin/servera-agent"]
