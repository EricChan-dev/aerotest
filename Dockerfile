# Stage 1: Build React 19 + TypeScript Web Studio (@aerotest/web)
FROM node:20-alpine AS web-builder
WORKDIR /src

ENV ELECTRON_SKIP_BINARY_DOWNLOAD=1 \
    COREPACK_ENABLE_DOWNLOAD_PROMPT=0

RUN corepack enable

COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY packages/protocol/ts/package.json ./packages/protocol/ts/package.json
COPY apps/web/package.json ./apps/web/package.json
COPY apps/desktop/package.json ./apps/desktop/package.json

RUN pnpm install --frozen-lockfile --filter @aerotest/web...

COPY packages/protocol/ts ./packages/protocol/ts
COPY apps/web ./apps/web

RUN pnpm --filter @aerotest/web build

# Stage 2: Compile static pure-Go binaries (CGO_ENABLED=0) with go:embed web bundle
FROM golang:1.24-alpine AS go-builder
WORKDIR /src

COPY go.work go.work.sum ./
COPY packages/protocol/go/go.mod ./packages/protocol/go/go.mod
COPY apps/agent/go.mod apps/agent/go.sum ./apps/agent/
COPY apps/server/go.mod apps/server/go.sum ./apps/server/

RUN go mod download

COPY packages/protocol/go ./packages/protocol/go
COPY apps/agent ./apps/agent
COPY apps/server ./apps/server
COPY --from=web-builder /src/apps/web/dist/ ./apps/server/internal/webdist/dist/

RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/aerotest-server ./apps/server/cmd/server && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/aerotest-agent ./apps/agent/cmd/agent

# Stage 3: Minimal runtime image with CA certs, timezone data, and ADB for Linux USB passthrough
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata android-tools && \
    mkdir -p /data

COPY --from=go-builder /out/aerotest-server /usr/local/bin/aerotest-server
COPY --from=go-builder /out/aerotest-agent /usr/local/bin/aerotest-agent

VOLUME ["/data"]
EXPOSE 8080

ENV AEROTEST_LISTEN=0.0.0.0:8080 \
    AEROTEST_DATA_DIR=/data

ENTRYPOINT ["/usr/local/bin/aerotest-server"]
